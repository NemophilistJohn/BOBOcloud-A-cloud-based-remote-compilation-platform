package docker

import (
	"bobocloud-server/internal/resourcecontrol"
	"bobocloud-server/internal/resourcegovernor"
	"context"
	"sync/atomic"
	"testing"
)

func TestAdaptiveLeaseNeverTakesIdleContainer(t *testing.T) {
	pool := &Pool{idlePool: map[string][]string{"image": {"old"}}, containerUser: map[string]string{"old": "owner"}}
	governor, err := resourcegovernor.New(resourcegovernor.NodeResources{Capacity: resourcegovernor.Resources{Slots: 1, MemoryBytes: 1024}})
	if err != nil {
		t.Fatal(err)
	}
	profiles := resourcecontrol.Profiles{}
	for workload := resourcecontrol.WorkloadRun; workload <= resourcecontrol.WorkloadNotebook; workload++ {
		profiles[workload] = resourcegovernor.Resources{Slots: 1, MemoryBytes: 512}
	}
	controller, err := resourcecontrol.New(governor, profiles, nil)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := controller.TryAcquireAdmission(resourcecontrol.Admission{Workload: resourcecontrol.WorkloadRun, OwnerID: "owner", ScopeID: "project", WorkloadID: "work", MemoryCeilingBytes: 512, MemoryMinimumBytes: 256})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	ctx := resourcecontrol.WithMemoryLease(context.Background(), lease)
	if id := pool.tryAdaptiveIdlePool(ctx, "image", "owner", ""); id != "" {
		t.Fatalf("reused container %q with another lease's cap and peak", id)
	}
	if len(pool.idlePool["image"]) != 1 {
		t.Fatal("adaptive acquisition consumed idle container")
	}
}
func TestDestroyJoinsMemoryMonitorBeforeRemoval(t *testing.T) {
	var stopped atomic.Bool
	pool := &Pool{memoryMonitors: map[string]func(){"container": func() { stopped.Store(true) }}, runDockerCommand: func(_ context.Context, args ...string) ([]byte, error) {
		if !stopped.Load() {
			t.Fatal("container removed before final memory sample")
		}
		return nil, nil
	}}
	if err := pool.destroyContainerContext(context.Background(), "container"); err != nil {
		t.Fatal(err)
	}
	if len(pool.memoryMonitors) != 0 {
		t.Fatal("destroyed container retained monitor")
	}
}
