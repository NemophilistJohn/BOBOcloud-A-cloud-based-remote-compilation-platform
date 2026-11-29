// Package runinput coordinates stdin demand independently of language and transport.
package runinput

import (
	"context"
	"errors"
	"sync"
	"time"
)

const WaitLimit = 40 * time.Second

var ErrTimeout = errors.New("Program stopped after 40 seconds waiting for input.")

type contextKey struct{}
type Wait struct {
	mu       sync.Mutex
	sequence int
	since    time.Time
	elapsed  time.Duration
	timer    *time.Timer
	expired  bool
	notify   func(id int, waiting bool)
	cancel   context.CancelCauseFunc
}

func WithWait(ctx context.Context, notify func(int, bool), cancel context.CancelCauseFunc) (context.Context, *Wait) {
	w := &Wait{notify: notify, cancel: cancel}
	return context.WithValue(ctx, contextKey{}, w), w
}
func From(ctx context.Context) *Wait { w, _ := ctx.Value(contextKey{}).(*Wait); return w }

// Observe is shared by process probes and cooperative runtime adapters.
func (w *Wait) Observe(blocked bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.expired {
		return
	}
	now := time.Now()
	if !w.since.IsZero() && now.Sub(w.since) >= WaitLimit {
		w.expired = true
		w.cancel(ErrTimeout)
		return
	}
	if blocked && w.since.IsZero() {
		w.sequence++
		w.since = now
		id := w.sequence
		w.timer = time.AfterFunc(WaitLimit, func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.sequence == id && !w.since.IsZero() && !w.expired {
				w.expired = true
				w.cancel(ErrTimeout)
			}
		})
		w.notify(w.sequence, true)
	} else if !blocked && !w.since.IsZero() {
		w.endLocked(now)
	}
}
func (w *Wait) endLocked(now time.Time) {
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.elapsed += now.Sub(w.since)
	w.since = time.Time{}
	w.notify(w.sequence, false)
}

// Submit atomically pairs an acknowledged line with its pending read. ID zero
// permits legacy clients and explicit manual input when a probe is unavailable.
func (w *Wait) Submit(id int, data string, enqueue func(string) bool) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.expired || data == "" || (id != 0 && (id != w.sequence || w.since.IsZero())) {
		return true
	}
	now := time.Now()
	if !w.since.IsZero() && now.Sub(w.since) >= WaitLimit {
		w.expired = true
		w.cancel(ErrTimeout)
		return true
	}
	if !enqueue(data) {
		return false
	}
	if !w.since.IsZero() {
		w.endLocked(now)
	}
	return true
}
func (w *Wait) waitTime() time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	total := w.elapsed
	if !w.since.IsZero() {
		total += time.Since(w.since)
	}
	return total
}

// Time spent waiting for a person does not consume the process step budget.
// The enclosing session deadline continues to bound total wall time.
func StepContext(ctx context.Context, budget time.Duration, interactive bool) (context.Context, context.CancelFunc) {
	w := From(ctx)
	if !interactive || w == nil {
		return context.WithTimeout(ctx, budget)
	}
	step, cancel := context.WithCancelCause(ctx)
	start, base := time.Now(), w.waitTime()
	go func() {
		timer := time.NewTimer(budget)
		defer timer.Stop()
		for {
			select {
			case <-step.Done():
				return
			case <-timer.C:
				left := budget - time.Since(start) + (w.waitTime() - base)
				if left <= 0 {
					cancel(context.DeadlineExceeded)
					return
				}
				timer.Reset(left)
			}
		}
	}()
	return step, func() { cancel(context.Canceled) }
}

// Watch polls only while an interactive step is alive and joins its observer
// before the next step can inherit this run's input state.
func Watch(ctx context.Context, probe func(context.Context) bool) func() {
	w := From(ctx)
	if w == nil {
		return func() {}
	}
	watch, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer w.Observe(false)
		tick := time.NewTicker(150 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-watch.Done():
				return
			case <-tick.C:
				blocked := probe(watch)
				if watch.Err() == nil {
					w.Observe(blocked)
				}
			}
		}
	}()
	return func() { stop(); <-done }
}
