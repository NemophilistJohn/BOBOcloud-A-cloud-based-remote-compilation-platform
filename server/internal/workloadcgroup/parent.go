package workloadcgroup

import (
	"bobocloud-server/internal/hostresource"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

var state struct {
	sync.RWMutex
	root, argument string
	budget         int64
}

// Configure verifies an administrator-provisioned, dedicated cgroup v2 parent.
// It never creates privileged groups or changes ownership. A failure leaves
// adaptive allocation disabled, retaining static per-container hard limits.
func Configure(ctx context.Context, root string, budget int64) error {
	state.Lock()
	defer state.Unlock()
	state.root, state.argument, state.budget = "", "", 0
	if runtime.GOOS != "linux" || root == "" {
		return fmt.Errorf("dedicated workload cgroup not configured")
	}
	clean := filepath.Clean(root)
	if !filepath.IsAbs(clean) || !strings.HasPrefix(clean, "/sys/fs/cgroup/") || clean != root || budget <= 0 {
		return fmt.Errorf("invalid workload cgroup or budget")
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil || real != root {
		return fmt.Errorf("workload parent must be a real cgroup directory")
	}
	for _, item := range []struct {
		name string
		want int64
	}{{"memory.max", budget}, {"memory.swap.max", 0}} {
		value, err := readNumber(filepath.Join(root, item.name))
		if err != nil || value != item.want {
			return fmt.Errorf("workload %s does not match enforced budget", item.name)
		}
	}
	controllers, err := os.ReadFile(filepath.Join(root, "cgroup.controllers"))
	if err != nil || !contains(string(controllers), "memory") {
		return fmt.Errorf("workload memory controller unavailable")
	}
	raw, err := exec.CommandContext(ctx, "docker", "info", "--format", "{{.CgroupDriver}} {{.CgroupVersion}}").Output()
	if err != nil {
		return fmt.Errorf("inspect docker cgroup driver: %w", err)
	}
	fields := strings.Fields(string(raw))
	if len(fields) != 2 || fields[1] != "2" {
		return fmt.Errorf("docker cgroup v2 required")
	}
	argument := strings.TrimPrefix(root, "/sys/fs/cgroup")
	if fields[0] == "systemd" {
		argument = filepath.Base(root)
		if !strings.HasSuffix(argument, ".slice") {
			return fmt.Errorf("systemd Docker requires an administrator provisioned slice parent")
		}
		actual, inspectErr := exec.CommandContext(ctx, "systemctl", "show", argument, "--property=ControlGroup", "--value").Output()
		if inspectErr != nil || filepath.Join("/sys/fs/cgroup", strings.TrimSpace(string(actual))) != root {
			return fmt.Errorf("systemd Docker parent does not resolve to verified cgroup")
		}
	} else if fields[0] != "cgroupfs" {
		return fmt.Errorf("unsupported docker cgroup driver")
	}
	if fields[0] == "cgroupfs" {
		subtree, readErr := os.ReadFile(filepath.Join(root, "cgroup.subtree_control"))
		if readErr != nil || !contains(string(subtree), "memory") {
			return fmt.Errorf("cgroupfs workload memory controller is not delegated")
		}
	}
	if _, err := readNumber(filepath.Join(root, "memory.current")); err != nil {
		return err
	}
	state.root, state.argument, state.budget = root, argument, budget
	return nil
}
func contains(raw, token string) bool {
	for _, x := range strings.Fields(raw) {
		if x == token {
			return true
		}
	}
	return false
}
func readNumber(path string) (int64, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("invalid cgroup value %s", path)
	}
	return n, nil
}
func Enabled() bool { state.RLock(); defer state.RUnlock(); return state.root != "" }
func DockerArgs() []string {
	state.RLock()
	defer state.RUnlock()
	if state.argument == "" {
		return nil
	}
	return []string{"--cgroup-parent", state.argument}
}

// VerifyLeaf rejects Docker placement outside the verified kernel budget.
func VerifyLeaf(path string) error {
	state.RLock()
	defer state.RUnlock()
	if state.root == "" {
		return fmt.Errorf("workload cgroup unavailable")
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(state.root, real)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("container outside workload parent")
	}
	subtree, readErr := os.ReadFile(filepath.Join(state.root, "cgroup.subtree_control"))
	if readErr != nil || !contains(string(subtree), "memory") {
		return fmt.Errorf("workload leaf memory controller is not enabled")
	}
	limit, err := readNumber(filepath.Join(state.root, "memory.max"))
	if err != nil || limit != state.budget {
		return fmt.Errorf("workload parent budget changed")
	}
	return nil
}

var charged struct {
	sync.Mutex
	next   uint64
	leaves map[uint64]chargedLeaf
}

type chargedLeaf struct {
	path    string
	ceiling int64
}

// TrackLeaf holds usage credit only while its charged runtime is alive.
func TrackLeaf(path string, hardBytes int64) (func(), error) {
	if hardBytes <= 0 {
		return nil, fmt.Errorf("invalid charged memory")
	}
	if err := VerifyLeaf(path); err != nil {
		return nil, err
	}
	charged.Lock()
	if charged.leaves == nil {
		charged.leaves = make(map[uint64]chargedLeaf)
	}
	charged.next++
	id := charged.next
	charged.leaves[id] = chargedLeaf{path, hardBytes}
	charged.Unlock()
	var once sync.Once
	return func() { once.Do(func() { charged.Lock(); delete(charged.leaves, id); charged.Unlock() }) }, nil
}
func CurrentChargedUsage() (int64, bool) {
	state.RLock()
	root, budget := state.root, state.budget
	state.RUnlock()
	limit, err := readNumber(filepath.Join(root, "memory.max"))
	if root == "" || err != nil || limit != budget {
		return 0, false
	}
	charged.Lock()
	defer charged.Unlock()
	var total int64
	for _, leaf := range charged.leaves {
		if VerifyLeaf(leaf.path) != nil {
			continue
		}
		n, err := readNumber(filepath.Join(leaf.path, "memory.current"))
		if err != nil {
			continue
		}
		total += min(n, leaf.ceiling)
	}
	return total, true
}

// AvailableMemory applies credit at each host/ancestor constraint independently.
func AvailableMemory() (int64, bool) {
	resident, _ := CurrentChargedUsage()
	state.RLock()
	root := state.root
	state.RUnlock()
	return hostresource.AvailableMemoryWithCredit(root, resident)
}
