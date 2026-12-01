package resourcecontrol

import (
	"bobocloud-server/internal/memoryhistory"
	"bobocloud-server/internal/resourcegovernor"
	"context"
	"os"
	"time"
)

type MemoryPredictor interface {
	Limits(key, class string, floor, ceiling int64) (high, hard int64)
	ObserveRun(key, class string, o memoryhistory.Observation)
}

func (c *Controller) SetMemoryPredictor(p MemoryPredictor) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.memoryPredictor = p
}

func (c *Controller) newLeaseLocked(inner *resourcegovernor.Lease, a Admission, r resourcegovernor.Resources) *Lease {
	return &Lease{controller: c, inner: inner, workload: a.Workload, resources: r, admission: a, observation: memoryhistory.Observation{StartedAt: time.Now().UnixNano()}}
}

func (l *Lease) InitialMemoryBytes() int64 {
	if l == nil || l.admission.MemoryCeilingBytes == 0 {
		return 0
	}
	return l.resources.MemoryBytes
}

func (l *Lease) InitialHighBytes() int64 {
	if l == nil {
		return 0
	}
	return l.admission.memoryHigh
}

func (l *Lease) SetMemorySuccess(success bool) {
	if l == nil {
		return
	}
	l.memoryMu.Lock()
	l.observation.Success = success
	l.memoryMu.Unlock()
}

func (l *Lease) ObserveMemory(peak int64, highHit, leafOOM bool) {
	if l == nil {
		return
	}
	l.memoryMu.Lock()
	defer l.memoryMu.Unlock()
	o := &l.observation
	o.Peak = max(o.Peak, peak)
	o.HighHit = o.HighHit || highHit
	o.OOM = o.OOM || leafOOM
}

func (l *Lease) recordMemory() {
	a := l.admission
	if a.memoryHigh == 0 || a.MemoryKey == "" {
		return
	}
	l.memoryMu.Lock()
	o := l.observation
	l.memoryMu.Unlock()
	if o.Peak <= 0 && !o.OOM {
		return
	}
	o.High, o.Max = a.memoryHigh, l.resources.MemoryBytes
	c := l.controller
	c.mu.Lock()
	p := c.memoryPredictor
	c.mu.Unlock()
	if p != nil {
		p.ObserveRun(a.MemoryKey, a.MemoryClass, o)
	}
}

type memoryLeaseContextKey struct{}

func WithMemoryLease(ctx context.Context, l *Lease) context.Context {
	if l == nil || l.InitialMemoryBytes() == 0 {
		return ctx
	}
	return context.WithValue(ctx, memoryLeaseContextKey{}, l)
}
func MemoryLeaseFromContext(ctx context.Context) *Lease {
	if ctx == nil {
		return nil
	}
	l, _ := ctx.Value(memoryLeaseContextKey{}).(*Lease)
	return l
}

// Cgroup byte limits resolve to whole kernel pages. Round predictions upward
// within the administrator's representable hard ceiling before charging them.
func pageGrant(value, ceiling int64) int64 {
	page := int64(os.Getpagesize())
	if ceiling < page {
		return value
	}
	maximum := ceiling - ceiling%page
	if value >= maximum {
		return maximum
	}
	remainder := value % page
	if remainder == 0 {
		return value
	}
	return value + page - remainder
}
