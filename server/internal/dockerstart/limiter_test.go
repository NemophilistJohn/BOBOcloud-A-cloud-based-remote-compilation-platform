package dockerstart

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestLimitCancellationAndRelease(t *testing.T) {
	l := NewLimiter(1)
	release, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := l.TryAcquire(); ok {
		t.Fatal("background start bypassed full limit")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := l.Acquire(ctx); done <- err }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled start remained blocked")
	}
	release()
	release()
	next, ok := l.TryAcquire()
	if !ok {
		t.Fatal("permit leaked after cancellation")
	}
	next()
}
func TestConcurrentStartsBounded(t *testing.T) {
	l := NewLimiter(2)
	a, _ := l.Acquire(context.Background())
	b, _ := l.Acquire(context.Background())
	entered := make(chan func(), 1)
	go func() { release, _ := l.Acquire(context.Background()); entered <- release }()
	select {
	case <-entered:
		t.Fatal("third start passed limit")
	case <-time.After(20 * time.Millisecond):
	}
	a()
	select {
	case release := <-entered:
		release()
	case <-time.After(time.Second):
		t.Fatal("released capacity did not wake start")
	}
	b()
}
