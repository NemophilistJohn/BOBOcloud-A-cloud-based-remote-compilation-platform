//go:build linux && privileged_integration

package docker

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"bobocloud-server/internal/runinput"
	"bobocloud-server/internal/session"
)

// The CLI itself always reads its input pipe. Only the process inside the
// container can indicate that the user's program is actually waiting.
func TestContainerInputDemand(t *testing.T) {
	image := os.Getenv("BOBO_LSP_TEST_IMAGE")
	if image == "" {
		t.Fatal("BOBO_LSP_TEST_IMAGE is required")
	}
	base, stop := context.WithTimeout(context.Background(), 55*time.Second)
	defer stop()
	raw, err := exec.CommandContext(base, "docker", "run", "--pull=never", "-d", "--network=none", "--user=10001:10001", "--cap-drop=ALL", "--read-only", "--tmpfs=/tmp:rw,exec,mode=1777,size=32m", image, "sleep", "65").CombinedOutput()
	if err != nil {
		t.Fatalf("start container: %v %s", err, raw)
	}
	id := strings.TrimSpace(string(raw))
	defer func() {
		if data, err := exec.Command("docker", "rm", "-f", id).CombinedOutput(); err != nil {
			t.Errorf("cleanup: %s %v", data, err)
		}
	}()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	ctx, cancel := context.WithCancelCause(base)
	defer cancel(nil)
	waits := make(chan int, 8)
	ctx, observer := runinput.WithWait(ctx, func(id int, waiting bool) {
		if waiting {
			waits <- id
		}
	}, cancel)
	writer := session.NewWebSocketWriter(session.NewBroadcastRunChannel("test", func(event any) bool { t.Logf("process event: %v", event); return true }), 1024)
	program := []string{"sh", "-c", "echo start; sleep 1; a=$(head -n 1); b=$(head -n 1); echo \"$a:$b\""}
	switch os.Getenv("BOBO_TEST_INPUT_LANGUAGE") {
	case "python":
		program = []string{"python3", "-c", "import time; print('start',flush=True); time.sleep(1); print(input()+':'+input())"}
	case "node":
		program = []string{"node", "-e", "console.log('start');setTimeout(()=>{const r=require('readline').createInterface({input:process.stdin});r.question('',a=>r.question('',b=>{console.log(a+':'+b);r.close();process.stdin.destroy()}))},1000)"}
	case "c":
		program = []string{"sh", "-c", `printf '%s\n' '#include <stdio.h>' '#include <unistd.h>' 'int main(){char a[8],b[8];puts("start");sleep(1);if(scanf("%7s%7s",a,b)==2)printf("%s:%s\n",a,b);}' | cc -x c - -o /tmp/input-check && exec /tmp/input-check`}
	}
	done := make(chan string, 1)
	go func() {
		result := dockerStreamProcess(ctx, id, program, "/", writer, "run:test", nil, r, 2048)
		done <- result.Stdout + result.Stderr
	}()
	start := time.Now()
	if os.Getenv("BOBO_TEST_INPUT_EXPIRY") == "1" {
		select {
		case <-waits:
		case <-ctx.Done():
			t.Fatal("no input wait")
		}
		since := time.Now()
		select {
		case <-done:
		case <-base.Done():
			t.Fatal("process did not exit after input timeout")
		}
		if context.Cause(ctx) != runinput.ErrTimeout || time.Since(since) < 39*time.Second || time.Since(since) > 45*time.Second {
			t.Fatalf("deadline: %s %v", time.Since(since), context.Cause(ctx))
		}
		return
	}
	for _, line := range []string{"one\n", "two\n"} {
		select {
		case waitID := <-waits:
			if time.Since(start) < 900*time.Millisecond {
				t.Fatal("input advertised before first read")
			}
			observer.Submit(waitID, line, func(s string) bool { _, err := w.WriteString(s); return err == nil })
		case got := <-done:
			t.Fatalf("program exited before input: %q", got)
		case <-ctx.Done():
			t.Fatal("stdin demand missing", ctx.Err())
		}
	}
	select {
	case got := <-done:
		if !strings.Contains(got, "one:two") {
			t.Fatal(got)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
