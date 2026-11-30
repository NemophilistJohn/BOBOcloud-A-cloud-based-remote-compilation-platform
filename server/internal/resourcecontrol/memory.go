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
	if controller.memoryAvailability != nil {
		if time.Since(controller.memoryProbeTime) >= 50*time.Millisecond {
			controller.memoryProbeValue, controller.memoryProbeKnown = controller.memoryAvailability()
			controller.memoryProbeTime = time.Now()
		}
		if live, known := controller.memoryProbeValue, controller.memoryProbeKnown; known {
			// Account for all outstanding promised memory, including work admitted
			// before its runtime has allocated it. Host RSS is deliberately not used
			// to credit reservations: unrelated processes may consume that memory.
			available.MemoryBytes = min(available.MemoryBytes, max(0, live-controller.memoryReserve-controller.used.MemoryBytes))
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
