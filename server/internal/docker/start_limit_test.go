package docker

import (
	"bobocloud-server/internal/dockerstart"
	"context"
	"errors"
	"testing"
	"time"
)

func TestPoolStartupLimitDoesNotLimitLiveContainers(t *testing.T) {
	entered := make(chan struct{}, 2)
	allow := make(chan struct{})
	pool := NewPool(0, 0, "", "", time.Hour, nil, nil, time.Minute, "", dockerstart.NewLimiter(1))
	t.Cleanup(pool.Shutdown)
	pool.createContainerHook = func(ctx context.Context, _ string, _ map[string]string, _ map[string]string) (string, error) {
		entered <- struct{}{}
		select {
		case <-allow:
			return "container", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	done := make(chan error, 1)
	go func() {
		_, err := pool.createContainer(context.Background(), "python", "python", nil, nil)
		done <- err
	}()
	<-entered
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := pool.createContainer(ctx, "python", "python", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second startup while first holds permit = %v", err)
	}
	if len(entered) != 0 {
		t.Fatal("second create reached Docker while the first start was in progress")
	}
	close(allow)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// The first container remains alive; a second can start immediately.
	ctx, cancel = context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := pool.createContainer(ctx, "python", "python", nil, nil); err != nil {
		t.Fatalf("live container consumed startup capacity: %v", err)
	}
}
