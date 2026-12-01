package resourcecontrol

import (
	"bobocloud-server/internal/resourcegovernor"
	"time"
)

// SetMemoryAvailability installs a live host/cgroup pressure guard. Unsupported
// platforms retain the fixed ledger bound. The probe runs under the admission
// lock so reservations cannot race each other.
func (controller *Controller) SetMemoryAvailability(probe func() (int64, bool), reserve int64) {
	controller.mu.Lock()
	defer controller.mu.Unlock()
	controller.memoryAvailability = probe
	controller.memoryReserve = max(reserve, 0)
	controller.memoryProbeTime = time.Time{}
}

func (controller *Controller) availableLocked() resourcegovernor.Resources {
	available := controller.governor.Available()
	if controller.memoryPressure {
		available.MemoryBytes = 0
		return available
	}
	if controller.memoryAvailability != nil {
		if time.Since(controller.memoryProbeTime) >= 50*time.Millisecond {
			controller.memoryProbeValue, controller.memoryProbeKnown = controller.memoryAvailability()
			controller.memoryProbeTime = time.Now()
		}
		if live, known := controller.memoryProbeValue, controller.memoryProbeKnown; known {
			// Account for all outstanding promised memory, including work admitted
			// before its runtime has allocated it. Host RSS is deliberately not used
			// to credit reservations: unrelated processes may consume that memory.
			// A verified workload probe may credit only live charged Docker leaves
			// at the matching host/ancestor constraints before returning headroom.
			promised := controller.used.MemoryBytes
			available.MemoryBytes = min(available.MemoryBytes, max(0, live-controller.memoryReserve-promised))
		}
	}
	return available
}

func (controller *Controller) tryAcquireLocked(admission Admission, resources resourcegovernor.Resources) (*resourcegovernor.Lease, error) {
	available := controller.availableLocked()
	if resources.MemoryBytes > available.MemoryBytes {
		return nil, &resourcegovernor.Rejection{Code: resourcegovernor.RejectionInsufficientResources, Reasons: []resourcegovernor.RejectionReason{{Code: resourcegovernor.ReasonInsufficientAmount, Resource: resourcegovernor.ResourceMemoryBytes, Requested: resources.MemoryBytes, Available: available.MemoryBytes}}}
	}
	return controller.governor.TryAcquire(governorRequest(admission, resources))
}

// SetMemoryPressure pauses new memory promises while the kernel reports sustained stalls.
func (controller *Controller) SetMemoryPressure(active bool) {
	controller.mu.Lock()
	if controller.memoryPressure == active {
		controller.mu.Unlock()
		return
	}
	controller.memoryPressure = active
	events := controller.dispatchLocked(time.Now())
	depths := controller.queueDepthsLocked()
	used := controller.used.Clone()
	controller.mu.Unlock()
	controller.publish(events, depths, controller.queue != nil, used, len(events) > 0)
}
