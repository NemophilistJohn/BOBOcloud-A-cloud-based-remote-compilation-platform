package runinput

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestProcessProbeMatchesStdinAcrossChildProcesses(t *testing.T) {
	for _, tc := range []struct {
		name, script string
		blocked      bool
	}{
		{"read", "read a", true},
		{"child", "sh -c 'read a'; exit $?", true},
		{"quiet", "sleep 1", false},
		{"output", "echo prompt; sleep 1", false},
		{"redirected", "sleep 1 | cat", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			defer w.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "sh", "-c", tc.script)
			cmd.Stdin = r
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { w.Close(); cancel(); cmd.Wait() }()
			probe := ProcessProbe(cmd.Process.Pid)
			until := time.Now().Add(600 * time.Millisecond)
			for time.Now().Before(until) {
				if probe(ctx) {
					if !tc.blocked {
						t.Fatal("unrelated wait detected")
					}
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			if tc.blocked {
				t.Fatal("missed stdin read")
			}
		})
	}
}
