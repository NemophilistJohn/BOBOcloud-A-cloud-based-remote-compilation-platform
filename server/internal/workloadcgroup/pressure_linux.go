//go:build linux

package workloadcgroup

import (
	"context"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

func pressureAvg(f *os.File) (float64, error) {
	b := make([]byte, 2048)
	n, e := f.ReadAt(b, 0)
	if n == 0 {
		return 0, e
	}
	for _, line := range strings.Split(string(b[:n]), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && fields[0] == "some" {
			for _, x := range fields[1:] {
				if strings.HasPrefix(x, "avg10=") {
					return strconv.ParseFloat(strings.TrimPrefix(x, "avg10="), 64)
				}
			}
		}
	}
	return 0, fmt.Errorf("missing PSI some avg10")
}

// WatchPressure registers a kernel PSI trigger. Missing delegation/PSI returns an
// error so callers retain static admission. It uses epoll, a wake pipe and a
// one-shot expiry timer; there is no idle sampling loop.
func WatchPressure(ctx context.Context, options PressureOptions, notify func(bool)) (func(), error) {
	options = options.normalized()
	state.RLock()
	root := state.root
	state.RUnlock()
	if root == "" {
		return func() {}, fmt.Errorf("workload parent unavailable")
	}
	f, e := os.OpenFile(filepath.Join(root, "memory.pressure"), os.O_RDWR, 0)
	if e != nil {
		return func() {}, e
	}
	trigger := fmt.Sprintf("some %d %d", options.Stall.Microseconds(), options.Window.Microseconds())
	if _, e = f.WriteString(trigger); e != nil {
		f.Close()
		return func() {}, e
	}
	ep, e := unix.EpollCreate1(unix.EPOLL_CLOEXEC)
	if e != nil {
		f.Close()
		return func() {}, e
	}
	var wake [2]int
	if e = unix.Pipe2(wake[:], unix.O_CLOEXEC|unix.O_NONBLOCK); e != nil {
		f.Close()
		unix.Close(ep)
		return func() {}, e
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
	cleanup := func() {
		wakeMu.Lock()
		defer wakeMu.Unlock()
		closed = true
		f.Close()
		unix.Close(ep)
		unix.Close(wake[0])
		unix.Close(wake[1])
	}
	for _, item := range []struct {
		fd     int
		events uint32
	}{{int(f.Fd()), unix.EPOLLPRI | unix.EPOLLERR}, {wake[0], unix.EPOLLIN}} {
		if e = unix.EpollCtl(ep, unix.EPOLL_CTL_ADD, item.fd, &unix.EpollEvent{Fd: int32(item.fd), Events: item.events}); e != nil {
			cleanup()
			return func() {}, e
		}
	}
	done := make(chan struct{})
	joined := make(chan struct{})
	var once sync.Once
	go func() {
		select {
		case <-ctx.Done():
			wakeWatcher()
		case <-done:
		}
	}()
	go func() {
		defer close(joined)
		defer cleanup()
		defer close(done)
		active := false
		var until, timeLimit time.Time
		set := func(v bool) {
			if active != v {
				active = v
				if notify != nil {
					notify(v)
				}
			}
		}
		defer set(false)
		events := make([]unix.EpollEvent, 2)
		for {
			timeout := -1
			if active {
				timeout = max(1, int(time.Until(until).Milliseconds()))
			}
			n, e := unix.EpollWait(ep, events, timeout)
			if e == unix.EINTR {
				continue
			}
			if e != nil {
				return
			}
			signaled := false
			for _, ev := range events[:n] {
				if int(ev.Fd) == wake[0] {
					return
				}
				if int(ev.Fd) == int(f.Fd()) {
					signaled = true
				}
			}
			if signaled {
				if _, e := pressureAvg(f); e != nil {
					return
				}
				now := time.Now()
				until = now.Add(options.Hold)
				timeLimit = now.Add(6 * options.Hold)
				set(true)
			} else if active {
				avg, e := pressureAvg(f)
				available, known := int64(0), false
				if options.PhysicalAvailable != nil {
					available, known = options.PhysicalAvailable()
				}
				// Hysteresis expires after a bounded quiet interval even if telemetry is stale.
				if e == nil && time.Now().Before(timeLimit) && pressureStillActive(avg, available, known, options.MinimumPhysicalBytes) {
					until = time.Now().Add(options.Hold)
				} else {
					set(false)
				}
			}
		}
	}()
	return func() { once.Do(func() { wakeWatcher(); <-joined }) }, nil
}
