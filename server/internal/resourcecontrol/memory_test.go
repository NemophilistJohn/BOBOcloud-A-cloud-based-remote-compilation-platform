package resourcecontrol

import (
	"bobocloud-server/internal/resourcegovernor"
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLiveMemoryReservationsAreAtomic(t *testing.T) {
	controller := newFairQueueTestController(t, resourcegovernor.Resources{Slots: 100, MemoryBytes: 10000}, fairQueueTestPolicy(100, 100, 100))
	controller.SetMemoryAvailability(func() (int64, bool) { return 1000, true }, 100)
	var wg sync.WaitGroup
	leases := make(chan *Lease, 100)
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lease, err := controller.TryAcquireWithDemand(WorkloadRun, "owner", "work", resourcegovernor.Resources{MemoryBytes: 100})
			if err == nil {
				leases <- lease
			}
		}()
	}
	wg.Wait()
	close(leases)
	if len(leases) != 9 {
		t.Fatalf("admitted %d concurrent reservations, want 9", len(leases))
	}
	for lease := range leases {
		lease.Release()
	}
	if controller.Snapshot().Used.MemoryBytes != 0 {
		t.Fatal("memory reservation leak")
	}
}

func TestQueuedMemoryRecoversWithoutLeaseRelease(t *testing.T) {
	controller := newFairQueueTestController(t, resourcegovernor.Resources{Slots: 2, MemoryBytes: 1000}, fairQueueTestPolicy(4, 4, 4))
	var available atomic.Int64
	controller.SetMemoryAvailability(func() (int64, bool) { return available.Load(), true }, 0)
	results := make(chan fairQueueAcquireResult, 1)
	startFairQueueAcquire(context.Background(), controller, "memory", "owner", "project", resourcegovernor.Resources{MemoryBytes: 100}, results)
	waitForFairQueueDepth(t, controller, 1)
	available.Store(1000)
	select {
	case result := <-results:
		if result.err != nil {
			t.Fatal(result.err)
		}
		result.lease.Release()
	case <-time.After(time.Second):
		t.Fatal("external recovery did not wake queue")
	}
}

func TestSharedCPUDoesNotBlockLongLivedWork(t *testing.T) {
	governor, err := resourcegovernor.New(resourcegovernor.NodeResources{SharedCPU: true, Capacity: resourcegovernor.Resources{Slots: 3, CPUMillicores: 1000, MemoryBytes: 4096, PIDs: 64}})
	if err != nil {
		t.Fatal(err)
	}
	controller, err := NewWithQueue(governor, testProfiles(), nil, testQueuePolicy())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		lease, err := controller.Acquire(context.Background(), Admission{Workload: WorkloadLSP, OwnerID: "owner", ScopeID: "project"})
		if err != nil {
			t.Fatal(err)
		}
		defer lease.Release()
	}
	if governor.Available().CPUMillicores < 0 || governor.Snapshot().Available.CPUMillicores < 0 {
		t.Fatal("shared CPU exposes negative availability")
	}
	if governor.Snapshot().Used.CPUMillicores != 3000 {
		t.Fatal("CPU demand metric was lost")
	}
}

func TestPressureRetryIsSharedAndStopsOnDrain(t *testing.T) {
	controller := newFairQueueTestController(t, resourcegovernor.Resources{Slots: 1, MemoryBytes: 1000}, fairQueueTestPolicy(8, 8, 8))
	controller.SetMemoryAvailability(func() (int64, bool) { return 0, true }, 0)
	results := make(chan fairQueueAcquireResult, 4)
	for _, id := range []string{"one", "two", "three", "four"} {
		startFairQueueAcquire(context.Background(), controller, id, id, id, resourcegovernor.Resources{MemoryBytes: 100}, results)
	}
	waitForFairQueueDepth(t, controller, 4)
	controller.mu.Lock()
	timer := controller.pressureRetry
	controller.schedulePressureRetryLocked()
	if timer == nil || controller.pressureRetry != timer {
		controller.mu.Unlock()
		t.Fatal("queue did not share one retry timer")
	}
	controller.mu.Unlock()
	controller.BeginDrain(nil)
	controller.mu.Lock()
	remains := controller.pressureRetry != nil
	controller.mu.Unlock()
	if remains {
		t.Fatal("drain retained pressure retry")
	}
	for i := 0; i < 4; i++ {
		result := receiveFairQueueResult(t, results)
		if result.err == nil {
			t.Fatal("drained waiter was admitted")
		}
	}
}
