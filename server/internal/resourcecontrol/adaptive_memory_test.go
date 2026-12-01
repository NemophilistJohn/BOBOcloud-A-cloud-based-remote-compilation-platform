package resourcecontrol

import (
	"context"
	"testing"
	"time"

	"bobocloud-server/internal/memoryhistory"
	"bobocloud-server/internal/resourcegovernor"
)

type testMemoryPredictor struct{ observations []memoryhistory.Observation }

func (*testMemoryPredictor) Limits(key, class string, floor, ceiling int64) (int64, int64) {
	return 180, 300
}
func (p *testMemoryPredictor) ObserveRun(key, class string, o memoryhistory.Observation) {
	p.observations = append(p.observations, o)
}

func TestAdaptiveHardIsFullyReservedBeforeAdmission(t *testing.T) {
	c := newFairQueueTestController(t, resourcegovernor.Resources{Slots: 8, MemoryBytes: 500}, fairQueueTestPolicy(8, 8, 8))
	p := &testMemoryPredictor{}
	c.SetMemoryPredictor(p)
	a := Admission{Workload: WorkloadRun, MemoryKey: "entry", MemoryClass: "class", MemoryMinimumBytes: 100, MemoryCeilingBytes: 400}
	first, err := c.TryAcquireAdmission(a)
	if err != nil {
		t.Fatal(err)
	}
	if first.InitialHighBytes() != 180 || first.InitialMemoryBytes() != 300 || c.Snapshot().Used.MemoryBytes != 300 {
		t.Fatal("hard promise mismatch")
	}
	if _, err = c.TryAcquireAdmission(a); err == nil {
		t.Fatal("oversubscribed guaranteed work")
	}
	granted := make(chan *Lease, 1)
	go func() { l, _ := c.Acquire(context.Background(), a); granted <- l }()
	waitForFairQueueDepth(t, c, 1)
	first.ObserveMemory(160, false, false)
	first.SetMemorySuccess(true)
	first.Release()
	select {
	case l := <-granted:
		if l == nil {
			t.Fatal("waiting job lost")
		}
		l.Release()
	case <-time.After(time.Second):
		t.Fatal("release did not wake waiter")
	}
	if len(p.observations) != 1 || !p.observations[0].Success || p.observations[0].Peak != 160 || p.observations[0].Max != 300 {
		t.Fatal(p.observations)
	}
}

func TestUnsupportedDelegationAndImpossibleHard(t *testing.T) {
	c := newFairQueueTestController(t, resourcegovernor.Resources{Slots: 2, MemoryBytes: 500}, fairQueueTestPolicy(2, 2, 2))
	a := Admission{Workload: WorkloadTask, MemoryMinimumBytes: 100, MemoryCeilingBytes: 600}
	if _, err := c.Acquire(context.Background(), a); err == nil {
		t.Fatal("impossible hard admitted")
	}
	a.MemoryCeilingBytes = 300
	l, err := c.TryAcquireAdmission(a)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	if l.InitialMemoryBytes() != 300 || l.InitialHighBytes() != 0 {
		t.Fatal("incorrect static fallback")
	}
}
