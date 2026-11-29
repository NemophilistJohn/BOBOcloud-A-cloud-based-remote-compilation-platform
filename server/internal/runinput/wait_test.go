package runinput

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestIndependentReadsAndExecutionBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		base, cancel := context.WithCancelCause(context.Background())
		defer cancel(nil)
		var waits []int
		ctx, w := WithWait(base, func(id int, waiting bool) {
			if waiting {
				waits = append(waits, id)
			}
		}, cancel)
		step, stop := StepContext(ctx, 30*time.Second, true)
		defer stop()
		w.Observe(true)
		time.Sleep(39 * time.Second)
		calls := 0
		accept := func(string) bool { calls++; return true }
		w.Submit(1, "\n", accept)
		w.Observe(true)
		w.Submit(1, "late\n", accept)
		time.Sleep(39 * time.Second)
		if step.Err() != nil || calls != 1 || len(waits) != 2 || waits[1] != 2 {
			t.Fatalf("premature expiry or duplicate input: %v %v %d", step.Err(), waits, calls)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if !errors.Is(context.Cause(step), ErrTimeout) {
			t.Fatalf("cause: %v", context.Cause(step))
		}
	})
}
func TestComputeBudgetStillExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		base, cancel := context.WithCancelCause(context.Background())
		defer cancel(nil)
		ctx, _ := WithWait(base, func(int, bool) {}, cancel)
		step, stop := StepContext(ctx, time.Second, true)
		defer stop()
		<-step.Done()
		if !errors.Is(context.Cause(step), context.DeadlineExceeded) {
			t.Fatal(context.Cause(step))
		}
	})
}
