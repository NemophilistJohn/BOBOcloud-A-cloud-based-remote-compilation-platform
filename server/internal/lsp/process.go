package lsp

import (
	"bobocloud-server/internal/workloadcgroup"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"bobocloud-server/internal/dockerstart"
	"bobocloud-server/internal/metrics"
	"bobocloud-server/internal/resourcecontrol"
	"bobocloud-server/internal/runtimememory"
	"bobocloud-server/internal/safefile"
)

const (
	DockerWorkspaceRoot     = "/workspace"
	nodeDockerWorkspaceRoot = DockerWorkspaceRoot + "/project"
)

func dockerWorkspaceRoot(languageID string) string {
	if normalizeLanguage(languageID) == "node" {
		return nodeDockerWorkspaceRoot
	}
	return DockerWorkspaceRoot
}

type LaunchSpec struct {
	SessionID          string
	UserID             string
	Workspace          string
	CacheDir           string
	MountRoot          string
	LanguageID         string
	Mode               Mode
	RuntimeID          string
	RuntimeImage       string
	Server             ServerSpec
	Docker             bool
	MemoryLimit        string
	CPULimit           string
	DependencyView     AnalysisDependencyView
	SharedDependencies *SharedDependencies
	Metrics            *metrics.Registry
}

type Process interface {
	Stdin() io.WriteCloser
	Stdout() io.ReadCloser
	Wait() error
	Kill() error
}

type ProcessStarter interface {
	Start(context.Context, LaunchSpec) (Process, error)
}

type execProcess struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
}

type dockerProcess struct {
	Process
	name        string
	removal     dockerContainerRemoval
	releaseOnce sync.Once
	memoryStop  func()
	release     func()
}

type dockerContainerRemoval struct {
	mu         sync.Mutex
	confirmed  bool
	remove     func(string) error
	retryDelay time.Duration
}

func forceRemoveDockerContainer(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("Docker container name is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "docker", "rm", "-f", name).CombinedOutput()
	if err == nil {
		return inspectDockerContainerAbsent(name)
	}
	detail := strings.TrimSpace(string(output))
	lower := strings.ToLower(detail)
	if strings.Contains(lower, "no such container") || strings.Contains(lower, "no such object") {
		return nil
	}
	if detail == "" {
		return fmt.Errorf("remove Docker container %q: %w", name, err)
	}
	return fmt.Errorf("remove Docker container %q: %w: %s", name, err, detail)
}

func dockerInspectConfirmsAbsent(name string, output []byte, err error) error {
	detail := strings.TrimSpace(string(output))
	if err == nil {
		return fmt.Errorf("Docker container %q still exists after removal", name)
	}
	lower := strings.ToLower(detail)
	if strings.Contains(lower, "no such container") || strings.Contains(lower, "no such object") {
		return nil
	}
	if detail == "" {
		return fmt.Errorf("confirm Docker container %q removal: %w", name, err)
	}
	return fmt.Errorf("confirm Docker container %q removal: %w: %s", name, err, detail)
}

func inspectDockerContainerAbsent(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "docker", "inspect", "--type", "container", name).CombinedOutput()
	return dockerInspectConfirmsAbsent(name, output, err)
}

func (r *dockerContainerRemoval) try(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.confirmed {
		return nil
	}
	remove := r.remove
	if remove == nil {
		remove = forceRemoveDockerContainer
	}
	if err := remove(name); err != nil {
		return err
	}
	r.confirmed = true
	return nil
}

func (r *dockerContainerRemoval) wait(name string) {
	delay := r.retryDelay
	if delay <= 0 {
		delay = 250 * time.Millisecond
	}
	for attempt := 1; ; attempt++ {
		if err := r.try(name); err == nil {
			return
		} else if attempt == 1 || attempt%120 == 0 {
			slog.Warn("Waiting for Docker LSP container removal", "container", name, "attempt", attempt, "error", err)
		}
		time.Sleep(delay)
	}
}

func (p *dockerProcess) releaseMounts() {
	if p == nil {
		return
	}
	p.releaseOnce.Do(func() {
		if p.release != nil {
			p.release()
		}
	})
}

func (p *dockerProcess) Wait() error {
	// Confirm the container is gone before waiting on the attached Docker CLI.
	// A transient `docker rm` failure must not leave Wait blocked behind the
	// very container whose removal retry would otherwise run only afterwards.
	if p.memoryStop != nil {
		p.memoryStop()
	}
	p.removal.wait(p.name)
	killErr := p.Process.Kill()
	if errors.Is(killErr, os.ErrProcessDone) {
		killErr = nil
	}
	waitErr := p.Process.Wait()
	p.releaseMounts()
	return errors.Join(waitErr, killErr)
}

func (p *dockerProcess) Kill() error {
	if p.memoryStop != nil {
		p.memoryStop()
	}
	removalErr := p.removal.try(p.name)
	if removalErr != nil {
		// Keep a remover alive even if the attached Docker CLI or analyzer does
		// not react to stdin/stdout closure. Wait will join the same retry path.
		go p.removal.wait(p.name)
	}
	killErr := p.Process.Kill()
	if errors.Is(killErr, os.ErrProcessDone) {
		killErr = nil
	}
	return errors.Join(removalErr, killErr)
}

func (p *execProcess) Stdin() io.WriteCloser { return p.stdin }
func (p *execProcess) Stdout() io.ReadCloser { return p.stdout }
func (p *execProcess) Wait() error           { return p.cmd.Wait() }
func (p *execProcess) Kill() error {
	if p.cmd.Process == nil {
		return nil
	}
	return p.cmd.Process.Kill()
}

type ExecStarter struct{ StartLimiter *dockerstart.Limiter }

func analysisEnvironment(cache string, docker bool) map[string]string {
	base := cache
	if docker {
		base = "/analysis-cache"
	}
	return map[string]string{
		"BOBO_LSP_CACHE_DIR":  base,
		"XDG_CACHE_HOME":      filepath.ToSlash(filepath.Join(base, "xdg")),
		"GOCACHE":             filepath.ToSlash(filepath.Join(base, "go-build")),
		"GOMODCACHE":          filepath.ToSlash(filepath.Join(base, "go-mod")),
		"CARGO_HOME":          filepath.ToSlash(filepath.Join(base, "cargo-home")),
		"CARGO_TARGET_DIR":    filepath.ToSlash(filepath.Join(base, "cargo-target")),
		"GRADLE_USER_HOME":    filepath.ToSlash(filepath.Join(base, "gradle")),
		"NPM_CONFIG_CACHE":    filepath.ToSlash(filepath.Join(base, "npm")),
		"PYTHONPYCACHEPREFIX": filepath.ToSlash(filepath.Join(base, "python")),
		"JDTLS_WORKSPACE":     filepath.ToSlash(filepath.Join(base, "jdtls")),
		"MAVEN_OPTS":          "-Dmaven.repo.local=" + filepath.ToSlash(filepath.Join(base, "maven")),
	}
}

func commandEnvironment(spec LaunchSpec, docker bool) map[string]string {
	env := analysisEnvironment(spec.CacheDir, docker)
	env["BOBO_LSP_MODE"] = string(spec.Mode)
	if docker {
		env["HOME"] = "/analysis-cache/home"
	}
	for key, value := range spec.Server.Environment {
		env[key] = strings.ReplaceAll(value, "{{cacheDir}}", env["BOBO_LSP_CACHE_DIR"])
	}
	dependencies := spec.DependencyView.LocalEnvironment
	if docker {
		dependencies = spec.DependencyView.DockerEnvironment
	}
	for key, value := range dependencies {
		cache := spec.CacheDir
		if docker {
			cache = "/analysis-cache"
		}
		env[key] = strings.ReplaceAll(value, localAnalysisCachePlaceholder, filepath.ToSlash(cache))
	}
	return env
}

func numericContainerUser(uid, gid string) string {
	if _, err := strconv.ParseUint(uid, 10, 32); err != nil {
		return ""
	}
	if _, err := strconv.ParseUint(gid, 10, 32); err != nil {
		return ""
	}
	return uid + ":" + gid
}

func appendEnvironment(base []string, additional map[string]string) []string {
	out := append([]string(nil), base...)
	for key, value := range additional {
		out = append(out, key+"="+value)
	}
	return out
}

func expandCommand(command []string, spec LaunchSpec, docker bool) []string {
	cacheDir, workspace := spec.CacheDir, spec.Workspace
	if docker {
		cacheDir, workspace = "/analysis-cache", dockerWorkspaceRoot(spec.LanguageID)
	}
	out := make([]string, len(command))
	for i, value := range command {
		value = strings.ReplaceAll(value, "{{cacheDir}}", filepath.ToSlash(cacheDir))
		value = strings.ReplaceAll(value, "{{workspace}}", filepath.ToSlash(workspace))
		out[i] = strings.ReplaceAll(value, "{{mode}}", string(spec.Mode))
	}
	return out
}

func launchCommand(spec LaunchSpec, docker bool) []string {
	if docker {
		if spec.Mode == ModeFull {
			return spec.Server.Docker.FullCommand
		}
		return spec.Server.Docker.StandardCommand
	}
	if spec.Mode == ModeFull {
		return spec.Server.FullCommand
	}
	return spec.Server.StandardCommand
}

func (starter ExecStarter) Start(ctx context.Context, spec LaunchSpec) (Process, error) {
	if spec.Docker {
		return starter.startDockerProcess(ctx, spec)
	}
	workspace, err := safefile.RealDirectory(spec.Workspace)
	if err != nil {
		return nil, fmt.Errorf("local LSP workspace must be a real, unredirected directory: %w", err)
	}
	selected := launchCommand(spec, false)
	if len(selected) == 0 {
		return nil, fmt.Errorf("local language server command is not configured")
	}
	command := expandCommand(selected, spec, false)
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Dir = workspace
	cmd.Env = appendEnvironment(os.Environ(), commandEnvironment(spec, false))
	started := time.Now()
	process, err := startCommand(cmd, spec.SessionID)
	if spec.Metrics != nil {
		spec.Metrics.ObserveSince("lsp.adapter.launch", started)
	}
	return process, err
}

func startDockerProcess(ctx context.Context, spec LaunchSpec) (Process, error) {
	return (ExecStarter{}).startDockerProcess(ctx, spec)
}

func (starter ExecStarter) startDockerProcess(ctx context.Context, spec LaunchSpec) (Process, error) {
	image := strings.TrimSpace(spec.Server.Docker.Image)
	if image == "" {
		image = strings.TrimSpace(spec.RuntimeImage)
	}
	if image == "" {
		return nil, fmt.Errorf("Docker LSP image is not configured for %s", spec.LanguageID)
	}
	command := launchCommand(spec, true)
	if len(command) == 0 {
		return nil, fmt.Errorf("Docker LSP command is not configured for %s", spec.LanguageID)
	}
	command = expandCommand(command, spec, true)
	workspace, err := validateDockerMountSource(spec.Workspace)
	if err != nil {
		return nil, fmt.Errorf("LSP workspace changed before launch: %w", err)
	}
	cache, err := validateDockerMountSource(spec.CacheDir)
	if err != nil {
		return nil, fmt.Errorf("LSP cache changed before launch: %w", err)
	}
	name := "bobocloud-lsp-" + spec.SessionID
	if len(name) > 60 {
		name = name[:60]
	}
	mountStarted := time.Now()
	pinnedMounts, releasePinnedMounts, err := pinDockerDependencyMounts(spec.MountRoot, spec.SessionID, spec.DependencyView.Mounts)
	if spec.Metrics != nil {
		spec.Metrics.ObserveSince("lsp.process.mount", mountStarted)
	}
	if err != nil {
		return nil, err
	}
	releaseOnError := true
	defer func() {
		if releaseOnError {
			releasePinnedMounts()
		}
	}()
	containerWorkspace := dockerWorkspaceRoot(spec.LanguageID)
	args := []string{"run", "--rm", "-i", "--name", name, "--label", "bobocloud.lsp=true", "--label", "bobocloud.lsp.session=" + spec.SessionID, "--label", "bobocloud.lsp.user=" + safeLabel(spec.UserID), "--network", "none", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--pids-limit", "256", "--tmpfs", "/tmp:rw,noexec,nosuid,size=128m", "-v", workspace + ":" + containerWorkspace + ":ro", "-v", cache + ":/analysis-cache:rw", "-w", containerWorkspace}
	args = append(args, workloadcgroup.DockerArgs()...)
	if identity := containerUser(); identity != "" {
		args = append(args, "--user", identity)
	}
	for _, mount := range pinnedMounts {
		if !mount.ReadOnly {
			return nil, fmt.Errorf("dependency mount %q must be read-only", mount.Role)
		}
		hostPath, validateErr := validateDockerMountSource(mount.HostPath)
		if validateErr != nil {
			return nil, fmt.Errorf("dependency mount %q changed before launch: %w", mount.Role, validateErr)
		}
		args = append(args, "-v", hostPath+":"+mount.ContainerPath+":ro")
	}
	if lease := resourcecontrol.MemoryLeaseFromContext(ctx); lease != nil {
		if lease.InitialMemoryBytes() <= 0 {
			return nil, fmt.Errorf("invalid lease memory limit")
		}
		spec.MemoryLimit = strconv.FormatInt(lease.InitialMemoryBytes(), 10)
	}
	if resourcecontrol.MemoryLeaseFromContext(ctx) != nil {
		// Keep exit state until the lease records OOM; managed cleanup removes it.
		args = append(args[:1], args[2:]...)
	}
	if spec.MemoryLimit != "" {
		args = append(args, "--memory", spec.MemoryLimit, "--memory-swap", spec.MemoryLimit)
	}
	if spec.CPULimit != "" {
		args = append(args, "--cpus", spec.CPULimit)
	}
	for key, value := range commandEnvironment(spec, true) {
		args = append(args, "-e", key+"="+value)
	}
	gated := workloadcgroup.Enabled() && resourcecontrol.MemoryLeaseFromContext(ctx) != nil && resourcecontrol.MemoryLeaseFromContext(ctx).InitialHighBytes() > 0
	if gated {
		// Preserve the image ENTRYPOINT even though the shell gate temporarily
		// becomes PID 1. Explicit analyzer arguments replace only image CMD.
		raw, inspectErr := runtimememory.DockerCommand(ctx, "image", "inspect", "--format", "{{json .Config.Entrypoint}}", image)
		if inspectErr != nil {
			return nil, fmt.Errorf("inspect LSP image entrypoint: %w", inspectErr)
		}
		var entrypoint []string
		if jsonErr := json.Unmarshal(raw, &entrypoint); jsonErr != nil {
			return nil, fmt.Errorf("decode LSP image entrypoint: %w", jsonErr)
		}
		command = append(entrypoint, command...)
		args = append(args, "--entrypoint", "/bin/sh", image, "-c", "while [ ! -e /tmp/.bobocloud-memory-ready ]; do sleep 0.01; done; exec \"$@\"", "bobocloud-memory-gate")
	} else {
		args = append(args, image)
	}
	args = append(args, command...)
	releaseStart, err := starter.StartLimiter.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer releaseStart()
	launchStarted := time.Now()
	process, err := startCommand(exec.CommandContext(ctx, "docker", args...), spec.SessionID)
	if spec.Metrics != nil {
		spec.Metrics.ObserveSince("lsp.adapter.launch", launchStarted)
	}
	if err != nil {
		return nil, err
	}
	managed := &dockerProcess{Process: process, name: name, release: releasePinnedMounts}
	releaseOnError = false
	if err := dockerstart.WaitRunning(ctx, name); err != nil {
		_ = managed.Kill()
		go func() { _ = managed.Wait() }()
		return nil, err
	}
	if lease := resourcecontrol.MemoryLeaseFromContext(ctx); lease != nil {
		stop, monitorErr := runtimememory.StartChecked(name, lease, nil)
		if monitorErr != nil {
			_ = managed.Kill()
			go func() { _ = managed.Wait() }()
			return nil, monitorErr
		}
		managed.memoryStop = stop
		if gated {
			if out, gateErr := runtimememory.DockerCommand(ctx, "exec", name, "/bin/sh", "-c", "touch /tmp/.bobocloud-memory-ready"); gateErr != nil {
				_ = managed.Kill()
				go func() { _ = managed.Wait() }()
				return nil, fmt.Errorf("release LSP memory gate: %w: %s", gateErr, out)
			}
		}
	}
	return managed, nil
}

func validateDockerMountSource(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("resolve Docker mount source")
	}
	hostPath, err := safefile.RealDirectory(value)
	if err != nil {
		return "", fmt.Errorf("Docker mount source must be a real, unredirected directory: %w", err)
	}
	return hostPath, nil
}

func safeLabel(value string) string {
	var b strings.Builder
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
		if b.Len() >= 50 {
			break
		}
	}
	return b.String()
}

func cleanupDockerOrphanIDs(ids []string, remove func(string) error) error {
	var result error
	for _, id := range ids {
		if err := remove(id); err != nil {
			result = errors.Join(result, err)
		}
	}
	return result
}

// CleanupDockerOrphans removes analyzer containers left by an unclean server
// exit. It covers both current labels and the historical container-name
// convention, and succeeds only after every match is confirmed absent.
func CleanupDockerOrphans() error {
	ids, err := listDockerLSPOrphanIDs(dockerLSPOrphanFilters())
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	return cleanupDockerOrphanIDs(ids, forceRemoveDockerContainer)
}

// CleanupDockerOrphansContext is the startup-recovery variant. It keeps the
// legacy bounded API above while allowing SIGTERM to interrupt Docker commands
// before the process-wide shutdown budget is exhausted.
func CleanupDockerOrphansContext(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ids, err := listDockerLSPOrphanIDsContext(ctx, dockerLSPOrphanFilters())
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	return cleanupDockerOrphanIDs(ids, func(id string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		commandCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		output, err := exec.CommandContext(commandCtx, "docker", "rm", "-f", id).CombinedOutput()
		cancel()
		if err == nil {
			inspectCtx, cancelInspect := context.WithTimeout(ctx, 5*time.Second)
			inspectOutput, inspectErr := exec.CommandContext(inspectCtx, "docker", "inspect", "--type", "container", id).CombinedOutput()
			cancelInspect()
			return dockerInspectConfirmsAbsent(id, inspectOutput, inspectErr)
		}
		detail := strings.TrimSpace(string(output))
		lower := strings.ToLower(detail)
		if strings.Contains(lower, "no such container") || strings.Contains(lower, "no such object") {
			return nil
		}
		if detail == "" {
			return fmt.Errorf("remove Docker container %q: %w", id, err)
		}
		return fmt.Errorf("remove Docker container %q: %w: %s", id, err, detail)
	})
}

func dockerLSPOrphanFilters() []string {
	return []string{
		"label=bobocloud.lsp=true",
		// Older builds always used this name prefix even before every image
		// carried the explicit service label.
		"name=bobocloud-lsp-",
	}
}

func listDockerLSPOrphanIDs(filters []string) ([]string, error) {
	return listDockerLSPOrphanIDsContext(context.Background(), filters)
}

func listDockerLSPOrphanIDsContext(ctx context.Context, filters []string) ([]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	ids := make([]string, 0)
	for _, filter := range filters {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		commandCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		output, err := exec.CommandContext(commandCtx, "docker", "ps", "-aq", "--filter", filter).CombinedOutput()
		cancel()
		if err != nil {
			return nil, fmt.Errorf("list orphaned Docker LSP containers (%s): %w: %s", filter, err, strings.TrimSpace(string(output)))
		}
		for _, id := range strings.Fields(string(output)) {
			if _, exists := seen[id]; exists {
				continue
			}
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func startCommand(cmd *exec.Cmd, sessionID string) (Process, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	go func() {
		logged := &io.LimitedReader{R: stderr, N: 64 << 10}
		scanner := bufio.NewScanner(logged)
		for scanner.Scan() {
			slog.Debug("Language server stderr", "session_id", sessionID, "message", scanner.Text())
		}
		// Logging is bounded, but the pipe must remain drained or a verbose
		// analyzer can block after filling its stderr buffer.
		_, _ = io.Copy(io.Discard, stderr)
	}()
	return &execProcess{cmd: cmd, stdin: stdin, stdout: stdout}, nil
}

func readFrame(reader *bufio.Reader, maxBytes int) ([]byte, error) {
	contentLength := -1
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		name, value, found := strings.Cut(line, ":")
		if !found {
			return nil, fmt.Errorf("invalid LSP frame header")
		}
		if strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			length, parseErr := strconv.Atoi(strings.TrimSpace(value))
			if parseErr != nil || length < 0 {
				return nil, fmt.Errorf("invalid LSP content length")
			}
			contentLength = length
		}
	}
	if contentLength < 0 {
		return nil, fmt.Errorf("LSP frame is missing Content-Length")
	}
	if maxBytes > 0 && contentLength > maxBytes {
		return nil, fmt.Errorf("LSP frame exceeds %d bytes", maxBytes)
	}
	payload := make([]byte, contentLength)
	_, err := io.ReadFull(reader, payload)
	return payload, err
}

func writeFrame(writer io.Writer, payload []byte) error {
	if _, err := fmt.Fprintf(writer, "Content-Length: %d\r\n\r\n", len(payload)); err != nil {
		return err
	}
	_, err := writer.Write(payload)
	return err
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (w *lockedWriter) frame(payload []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return writeFrame(w.w, payload)
}
