package runinput

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// ProcessProbe follows stdin inherited by threads and descendants. Checking
// the actual descriptor also excludes processes blocked on unrelated pipes.
func ProcessProbe(pid int) func(context.Context) bool {
	root := "/proc/" + strconv.Itoa(pid)
	stdin, _ := os.Readlink(root + "/fd/0")
	return func(ctx context.Context) bool {
		if stdin == "" {
			return false
		}
		todo := []string{root}
		seen := map[string]bool{}
		budget := 256
		for len(todo) > 0 && budget > 0 && ctx.Err() == nil {
			p := todo[0]
			todo = todo[1:]
			if seen[p] {
				continue
			}
			seen[p] = true
			tasks, _ := os.ReadDir(p + "/task")
			for _, t := range tasks {
				if budget == 0 {
					break
				}
				budget--
				thread := filepath.Join(p, "task", t.Name())
				if readsStdin(thread, stdin) {
					return true
				}
				children, _ := os.ReadFile(thread + "/children")
				for _, child := range strings.Fields(string(children)) {
					if len(todo) < 256 {
						todo = append(todo, "/proc/"+child)
					}
				}
			}
		}
		return false
	}
}
func readsStdin(task, stdin string) bool {
	data, err := os.ReadFile(task + "/syscall")
	args := strings.Fields(string(data))
	if os.IsPermission(err) {
		return readsStdinByWaitChannel(task, stdin)
	}
	if err != nil || len(args) < 3 {
		return false
	}
	number, _ := strconv.Atoi(args[0])
	fd, err := strconv.ParseUint(args[1], 0, 32)
	if err != nil {
		return false
	}
	descriptor := strconv.FormatUint(fd, 10)
	target, _ := os.Readlink(task + "/fd/" + descriptor)
	if number == unix.SYS_READ || number == unix.SYS_READV {
		return target == stdin
	}
	// libuv and Go can register a nonblocking stdin pipe with epoll.
	if target != "anon_inode:[eventpoll]" {
		return false
	}
	where, _ := os.ReadFile(task + "/wchan")
	if !strings.Contains(string(where), "ep_") && !strings.Contains(string(where), "epoll") {
		return false
	}
	return epollReadsStdin(task, descriptor, stdin)
}

func epollReadsStdin(task, descriptor, stdin string) bool {
	info, _ := os.ReadFile(task + "/fdinfo/" + descriptor)
	for _, line := range strings.Split(string(info), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[0] != "tfd:" || fields[2] != "events:" {
			continue
		}
		events, _ := strconv.ParseUint(fields[3], 16, 32)
		if events&unix.EPOLLIN == 0 {
			continue
		}
		watched, _ := os.Readlink(task + "/fd/" + fields[1])
		if watched == stdin {
			return true
		}
	}
	return false
}

// Restricted Yama policies deny syscall inspection even for direct children.
// Match a sleeping pipe reader only when stdin is its sole readable pipe.
func readsStdinByWaitChannel(task, stdin string) bool {
	raw, _ := os.ReadFile(task + "/wchan")
	wait := strings.TrimSpace(string(raw))
	pipe := strings.HasSuffix(wait, "pipe_read") || strings.HasPrefix(wait, "pipe_wait")
	epoll := strings.Contains(wait, "ep_poll") || strings.Contains(wait, "epoll")
	if !pipe && !epoll {
		return false
	}
	descriptors, err := os.ReadDir(task + "/fd")
	if err != nil {
		return false
	}
	found := false
	for _, f := range descriptors {
		id := f.Name()
		target, err := os.Readlink(task + "/fd/" + id)
		if err != nil {
			continue
		}
		if epoll && target == "anon_inode:[eventpoll]" && epollReadsStdin(task, id, stdin) {
			return true
		}
		if !pipe || !strings.HasPrefix(target, "pipe:[") {
			continue
		}
		info, _ := os.ReadFile(task + "/fdinfo/" + id)
		for _, line := range strings.Split(string(info), "\n") {
			if !strings.HasPrefix(line, "flags:") {
				continue
			}
			flags, err := strconv.ParseUint(strings.TrimSpace(strings.TrimPrefix(line, "flags:")), 8, 64)
			if err != nil || flags&unix.O_ACCMODE == unix.O_WRONLY {
				continue
			}
			if target != stdin {
				return false
			}
			found = true
		}
	}
	return found
}
