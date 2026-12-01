//go:build linux

package runtimememory

import (
	"bobocloud-server/internal/workloadcgroup"
	"context"
	"fmt"
	"golang.org/x/sys/unix"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

func cgroupPath(pid string) string {
	n, e := strconv.Atoi(pid)
	if e != nil || n <= 0 {
		return ""
	}
	b, e := os.ReadFile(filepath.Join("/proc", pid, "cgroup"))
	if e != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "0::/") {
			return filepath.Join("/sys/fs/cgroup", strings.TrimPrefix(line, "0::/"))
		}
	}
	return ""
}
func readNumber(f *os.File) (int64, error) {
	b := make([]byte, 128)
	n, e := f.ReadAt(b, 0)
	if n == 0 {
		return 0, e
	}
	return strconv.ParseInt(strings.TrimSpace(string(b[:n])), 10, 64)
}
func eventCounts(f *os.File) (high, oom int64, err error) {
	b := make([]byte, 4096)
	n, e := f.ReadAt(b, 0)
	if n == 0 {
		return 0, 0, e
	}
	for _, line := range strings.Split(string(b[:n]), "\n") {
		v := strings.Fields(line)
		if len(v) != 2 {
			continue
		}
		c, e := strconv.ParseInt(v[1], 10, 64)
		if e != nil {
			return 0, 0, e
		}
		switch v[0] {
		case "high":
			high = c
		case "oom":
			oom += c
		}
	}
	return
}
func startPlatform(id, pid string, lease Lease) (func(), error) {
	if !workloadcgroup.Enabled() {
		return func() {}, nil
	}
	group := cgroupPath(pid)
	if group == "" {
		return nil, fmt.Errorf("configured workload parent requires a live local container PID")
	}
	if err := workloadcgroup.VerifyLeaf(group); err != nil {
		if len(workloadcgroup.DockerArgs()) > 0 {
			return nil, err
		}
		return func() {}, nil
	}
	// Open counters before launch. Never substitute current/RSS for a missing peak.
	peak, e := os.Open(filepath.Join(group, "memory.peak"))
	if e != nil {
		return func() {}, nil
	}
	events, e := os.Open(filepath.Join(group, "memory.events.local"))
	if e != nil {
		peak.Close()
		return func() {}, nil
	}
	cleanup := func() { peak.Close(); events.Close() }
	maxFile, e := os.Open(filepath.Join(group, "memory.max"))
	if e != nil {
		cleanup()
		return func() {}, nil
	}
	hard, e := readNumber(maxFile)
	maxFile.Close()
	if e != nil || hard != lease.InitialMemoryBytes() {
		cleanup()
		return nil, fmt.Errorf("cgroup memory.max differs from charged lease")
	}
	high := lease.InitialHighBytes()
	if high == 0 {
		cleanup()
		return func() {}, nil
	}
	if high < 0 || high > hard {
		cleanup()
		return nil, fmt.Errorf("invalid initial memory.high")
	}
	baselineHigh, baselineOOM, e := eventCounts(events)
	if e != nil {
		cleanup()
		return func() {}, nil
	}
	ep, e := unix.EpollCreate1(unix.EPOLL_CLOEXEC)
	if e != nil {
		cleanup()
		return func() {}, nil
	}
	var wake [2]int
	if e = unix.Pipe2(wake[:], unix.O_CLOEXEC|unix.O_NONBLOCK); e != nil {
		unix.Close(ep)
		cleanup()
		return func() {}, nil
	}
	var wakeMu sync.Mutex
	closed := false
	wakeWatcher := func() {
		wakeMu.Lock()
		defer wakeMu.Unlock()
		if !closed {
			_, _ = unix.Write(wake[1], []byte{1})
		}
	}
	closeAll := func() {
		wakeMu.Lock()
		defer wakeMu.Unlock()
		closed = true
		unix.Close(wake[0])
		unix.Close(wake[1])
		unix.Close(ep)
		cleanup()
	}
	if e = unix.EpollCtl(ep, unix.EPOLL_CTL_ADD, int(events.Fd()), &unix.EpollEvent{Events: unix.EPOLLPRI | unix.EPOLLERR, Fd: int32(events.Fd())}); e != nil {
		closeAll()
		return func() {}, nil
	}
	if e = unix.EpollCtl(ep, unix.EPOLL_CTL_ADD, wake[0], &unix.EpollEvent{Events: unix.EPOLLIN, Fd: int32(wake[0])}); e != nil {
		closeAll()
		return func() {}, nil
	}
	highPath := filepath.Join(group, "memory.high")
	if e = os.WriteFile(highPath, []byte(strconv.FormatInt(high, 10)), 0600); e != nil {
		if os.Getenv("BOBOCLOUD_DELEGATE_MEMORY_HIGH") == "1" {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			resolved, inspectErr := DockerCommand(ctx, "inspect", "--format", "{{.Id}}", id)
			helperErr := inspectErr
			if inspectErr == nil {
				helperErr = exec.CommandContext(ctx, "sudo", "-n", "/usr/local/libexec/bobocloud-delegate-memory-high", strings.TrimSpace(string(resolved))).Run()
			}
			cancel()
			if helperErr == nil {
				e = os.WriteFile(highPath, []byte(strconv.FormatInt(high, 10)), 0600)
			}
		}
		if e != nil {
			closeAll()
			return func() {}, nil
		}
	}
	untrack, trackErr := workloadcgroup.TrackLeaf(group, lease.InitialMemoryBytes())
	if trackErr != nil {
		closeAll()
		return nil, trackErr
	}
	joined := make(chan struct{})
	var once sync.Once
	go func() {
		defer close(joined)
		defer closeAll()
		defer untrack()
		hit, oom := false, false
		valid := true
		sample := func() {
			h, o, e := eventCounts(events)
			if e != nil {
				valid = false
				return
			}
			hit = hit || h > baselineHigh
			oom = oom || o > baselineOOM
			if hit {
				if err := os.WriteFile(highPath, []byte(strconv.FormatInt(hard, 10)), 0600); err != nil {
					valid = false
					slog.Error("Cannot relax workload memory.high; stopping workload", "container", id, "error", err)
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					_, killErr := DockerCommand(ctx, "kill", id)
					cancel()
					if killErr != nil {
						slog.Error("Cannot stop throttled workload", "container", id, "error", killErr)
					}
				}
			}
		}
		sample()
		ev := make([]unix.EpollEvent, 2)
		for {
			n, e := unix.EpollWait(ep, ev, -1)
			if e == unix.EINTR {
				continue
			}
			if e != nil {
				valid = false
				break
			}
			done := false
			for _, v := range ev[:n] {
				if int(v.Fd) == wake[0] {
					done = true
				}
			}
			sample()
			if done {
				break
			}
		}
		p, e := readNumber(peak)
		if valid && e == nil && p > 0 {
			lease.ObserveMemory(p, hit, oom)
		}
	}()
	return func() { once.Do(func() { wakeWatcher(); <-joined }) }, nil
}
