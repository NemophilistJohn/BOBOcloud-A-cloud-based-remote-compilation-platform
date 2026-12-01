package workloadcgroup

import "time"

// PressureOptions controls optional PSI admission backpressure. PhysicalAvailable
// is sampled only on an event and expiry; unknown telemetry never grants credit.
type PressureOptions struct {
	Window               time.Duration
	Stall                time.Duration
	Hold                 time.Duration
	MinimumPhysicalBytes int64
	PhysicalAvailable    func() (int64, bool)
}

func (o PressureOptions) normalized() PressureOptions {
	// Unprivileged PSI monitors require a multiple of the kernel's two-second window.
	const unit = 2 * time.Second
	o.Window = min(10*time.Second, max(unit, o.Window))
	o.Window = ((o.Window + unit - 1) / unit) * unit
	if o.Stall <= 0 {
		o.Stall = 500 * time.Millisecond
	}
	o.Stall = ((o.Stall + 499*time.Millisecond) / (500 * time.Millisecond)) * (500 * time.Millisecond)
	if o.Stall > o.Window {
		o.Stall = o.Window
	}
	if o.Hold <= 0 {
		o.Hold = 10 * time.Second
	}
	return o
}
func pressureStillActive(avg float64, available int64, known bool, floor int64) bool {
	return avg >= 2 || (known && floor > 0 && available < floor)
}
