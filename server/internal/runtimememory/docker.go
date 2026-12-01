// Package runtimememory binds a precharged lease to a Docker cgroup.
package runtimememory

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type Lease interface {
	InitialMemoryBytes() int64
	InitialHighBytes() int64
	ObserveMemory(peak int64, highHit, leafOOM bool)
}
type Command func(context.Context, ...string) ([]byte, error)

func DockerCommand(ctx context.Context, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, "docker", args...).CombinedOutput()
}

// StartChecked verifies the immutable hard cap before the caller releases user
// code. Unsupported local delegation keeps that cap and produces no samples.
func StartChecked(id string, lease Lease, command Command) (func(), error) {
	if lease == nil {
		return func() {}, nil
	}
	if command == nil {
		command = DockerCommand
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := command(ctx, "inspect", "--format", "{{.HostConfig.Memory}} {{.State.Pid}}", id)
	if err != nil {
		return nil, fmt.Errorf("verify container memory: %w", err)
	}
	fields := strings.Fields(string(out))
	if len(fields) != 2 {
		return nil, fmt.Errorf("invalid Docker memory inspection")
	}
	hard, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil || hard <= 0 || hard != lease.InitialMemoryBytes() {
		return nil, fmt.Errorf("container hard memory cap differs from charged lease")
	}
	return startPlatform(id, fields[1], lease)
}

// Start is retained for callers which cannot return errors; new launch paths use StartChecked.
func Start(id string, lease Lease, command Command) func() {
	stop, err := StartChecked(id, lease, command)
	if err != nil {
		return func() {}
	}
	return stop
}
