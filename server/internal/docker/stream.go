package docker

import (
	"bufio"
	"context"
	"crypto/rand"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"bobocloud-server/internal/model"
	"bobocloud-server/internal/ringbuffer"
	"bobocloud-server/internal/runinput"
	"bobocloud-server/internal/session"
	"bobocloud-server/internal/streamoutput"
)

// ExecStreaming 在容器内流式执行命令。
func (dp *Pool) ExecStreaming(ctx context.Context, containerID string, cmd []string, workDir string, output session.OutputWriter, stage string) *model.RunResult {
	result := dockerStreamProcess(ctx, containerID, cmd, workDir, output, stage, nil, nil, dp.outputRetainedBytes)
	if ctx.Err() != nil {
		dp.markContainerTainted(containerID)
	}
	return result
}

// ExecStreamingEnv 在容器内流式执行命令，并注入额外的环境变量（docker exec -e K=V）。
func (dp *Pool) ExecStreamingEnv(ctx context.Context, containerID string, cmd []string, workDir string, output session.OutputWriter, stage string, env map[string]string, stdin io.Reader) *model.RunResult {
	result := dockerStreamProcess(ctx, containerID, cmd, workDir, output, stage, env, stdin, dp.outputRetainedBytes)
	if ctx.Err() != nil {
		dp.markContainerTainted(containerID)
	}
	return result
}

func (dp *Pool) markContainerTainted(containerID string) {
	if dp == nil || strings.TrimSpace(containerID) == "" {
		return
	}
	dp.mu.Lock()
	if dp.taintedContainers == nil {
		dp.taintedContainers = make(map[string]bool)
	}
	dp.taintedContainers[containerID] = true
	dp.mu.Unlock()
}

func dockerStreamProcess(ctx context.Context, containerID string, command []string, workDir string, output session.OutputWriter, stage string, env map[string]string, stdin io.Reader, retainedBytes int) *model.RunResult {
	cmdDisplay := strings.Join(command, " ")
	output.WriteStatus(stage, fmt.Sprintf("[docker] %s", cmdDisplay))

	args := []string{"exec"}
	if stdin != nil {
		args = append(args, "-i")
	}
	for key, value := range env {
		args = append(args, "-e", key+"="+value)
	}
	if workDir != "" {
		args = append(args, "-w", workDir)
	}
	args = append(args, containerID)
	var marker string
	if runtime.GOOS == "linux" && stdin != nil && runinput.From(ctx) != nil {
		marker = "bobocloud-input-" + rand.Text()
		// Keep a recognizable parent inside the container. Its children inherit
		// the pipe read by the program, unlike the host-side docker CLI's stdin.
		args = append(args, "sh", "-c", `"$@"; exit $?`, marker)
	}
	args = append(args, command...)

	cmd := exec.CommandContext(ctx, "docker", args...)
	if stdin != nil {
		cmd.Stdin = stdin
	}
	stdoutPipe, stdoutErr := cmd.StdoutPipe()
	if stdoutErr != nil {
		output.WriteError(fmt.Sprintf("Docker stdout pipe failed: %v", stdoutErr))
		return &model.RunResult{Success: false, ReturnCode: 1}
	}
	stderrPipe, stderrErr := cmd.StderrPipe()
	if stderrErr != nil {
		output.WriteError(fmt.Sprintf("Docker stderr pipe failed: %v", stderrErr))
		return &model.RunResult{Success: false, ReturnCode: 1}
	}
	if err := cmd.Start(); err != nil {
		output.WriteError(fmt.Sprintf("Docker exec start failed: %v", err))
		return &model.RunResult{Success: false, ReturnCode: 1}
	}

	if marker != "" {
		watchCtx, stopWatch := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); observeContainerInput(watchCtx, containerID, marker) }()
		defer func() { stopWatch(); <-done }()
	}
	limit := retainedBytes
	if limit <= 0 {
		limit = 256 << 10
	}
	stdoutRetained := ringbuffer.New(limit)
	stderrRetained := ringbuffer.New(limit)
	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		_ = streamoutput.Forward(ctx, stdoutPipe, stdoutRetained, output, stage, false)
	}()
	go func() {
		defer readers.Done()
		_ = streamoutput.Forward(ctx, stderrPipe, stderrRetained, output, stage, true)
	}()
	readers.Wait()
	err := cmd.Wait()

	timedOut := context.Cause(ctx) == context.DeadlineExceeded
	if timedOut {
		output.WriteStderr(fmt.Sprintf("[%s] Process timed out", stage), stage)
	}
	returnCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			returnCode = exitErr.ExitCode()
		} else if !timedOut {
			returnCode = 1
		}
	}
	return &model.RunResult{
		Success:         returnCode == 0 && !timedOut,
		ReturnCode:      returnCode,
		Stdout:          stdoutRetained.String(),
		Stderr:          stderrRetained.String(),
		TimedOut:        timedOut,
		StdoutTruncated: stdoutRetained.Truncated(),
		StderrTruncated: stderrRetained.Truncated(),
	}
}

//go:embed stdin_probe.sh
var containerProbeScript string

// docker top identifies our unique launcher. On a restricted service account,
// inspect wait channels from inside the same container and UID. The observer
// has no extra capabilities, host mounts or access to other containers.
func observeContainerInput(ctx context.Context, containerID, marker string) {
	w := runinput.From(ctx)
	defer w.Observe(false)
	var pid int
	for pid == 0 && ctx.Err() == nil {
		lookup, cancel := context.WithTimeout(ctx, 2*time.Second)
		rows, _ := exec.CommandContext(lookup, "docker", "top", containerID, "-eo", "pid,args").Output()
		cancel()
		for _, line := range strings.Split(string(rows), "\n") {
			if strings.Contains(line, " "+marker+" ") {
				fields := strings.Fields(line)
				pid, _ = strconv.Atoi(fields[0])
				break
			}
		}
		if pid == 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
	if pid <= 0 {
		return
	}
	root := "/proc/" + strconv.Itoa(pid)
	if _, err := os.ReadFile(root + "/syscall"); err == nil {
		// A host observer that can read syscall arguments can identify the exact
		// read descriptor, including in runtimes without shell utilities.
		stop := runinput.Watch(ctx, runinput.ProcessProbe(pid))
		<-ctx.Done()
		stop()
		return
	}
	observeNamespaceInput(ctx, containerID, root, w)
}

func observeNamespaceInput(ctx context.Context, containerID, root string, w *runinput.Wait) {
	defer w.Observe(false)
	raw, err := os.ReadFile(root + "/status")
	if err != nil {
		return
	}
	var inner string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "NSpid:") {
			ids := strings.Fields(line)
			inner = ids[len(ids)-1]
			break
		}
	}
	if _, err := strconv.Atoi(inner); err != nil {
		return
	}
	cmd := exec.CommandContext(ctx, "docker", "exec", containerID, "sh", "-c", containerProbeScript, "stdin-observer", inner)
	stream, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if err = cmd.Start(); err != nil {
		return
	}
	scanner := bufio.NewScanner(stream)
	for scanner.Scan() {
		w.Observe(scanner.Text() == "1")
	}
	_ = cmd.Wait()
}
