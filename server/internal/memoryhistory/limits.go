package memoryhistory

// Observation describes a reliable measured peak and limits actually applied.
// Success must mean successful completion; unknown measurements are zero.
type Observation struct {
	Peak, High, Max       int64
	StartedAt             int64
	HighHit, OOM, Success bool
}

// ObserveRun records verified runs separately from legacy upward-only evidence.
func (h *History) ObserveRun(key, class string, o Observation) {
	if key == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	now := h.opts.Now()
	h.prune(now)
	k, c := hash(key), hash(class)
	e := h.entries[k]
	if e == nil || e.Class != c {
		if e == nil && len(h.entries) >= h.opts.MaxKeys {
			h.evict()
		}
		e = &entry{Class: c}
		h.entries[k] = e
	}
	peak := o.Peak
	// Completions from leases already running when OOM occurred cannot undo
	// its rebound or contribute post-OOM confidence. Keep any larger peak.
	if !o.OOM {
		for i := len(e.Samples) - 1; i >= 0; i-- {
			if r := e.Samples[i].Run; r != nil && r.StartedAt > 0 && o.StartedAt > 0 && o.StartedAt < r.StartedAt {
				return
			}
			if e.Samples[i].OOM && (o.StartedAt <= 0 || o.StartedAt <= e.Samples[i].At) {
				if peak > e.Samples[i].Bytes {
					e.Samples[i].Bytes = h.clamp(peak)
					h.dirty = true
				}
				return
			}
		}
	}
	if o.OOM {
		peak = larger(peak, o.Max)
		peak = grow(peak, peak/2, h.opts.MaxBytes)
	}
	if len(e.Samples) >= h.opts.SamplesPerKey {
		e.Samples = e.Samples[1:]
	}
	e.Samples = append(e.Samples, sample{Bytes: h.clamp(peak), At: now.UnixNano(), OOM: o.OOM, Run: &o})
	h.dirty = true
}
func grow(v, extra, ceiling int64) int64 {
	if v >= ceiling || extra >= ceiling-v {
		return ceiling
	}
	return v + extra
}
func larger(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
func bound(v, low, high int64) int64 {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

// Limits bounds high probing to one eighth per three verified runs and only
// lowers hard after four independent successful measurements near/contacting
// high. High contact is evidence only when the process completed successfully.
func (h *History) Limits(key, class string, floor, ceiling int64) (high, hard int64) {
	if floor < 1 {
		floor = 1
	}
	if ceiling < floor {
		ceiling = floor
	}
	estimate := h.Estimate(key, class)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.prune(h.opts.Now())
	high, hard = ceiling, ceiling
	if estimate > 0 {
		high = bound(grow(estimate, larger(estimate/2, 32<<20), ceiling), floor, ceiling)
	}
	e := h.entries[hash(key)]
	if key == "" || e == nil || e.Class != hash(class) {
		return
	}
	if e.PolicyCeiling != 0 && (e.PolicyFloor != floor || e.PolicyCeiling != ceiling) {
		for i := range e.Samples {
			e.Samples[i].Run = nil
		}
	}
	e.PolicyFloor, e.PolicyCeiling = floor, ceiling
	h.dirty = true
	last := e.Samples[len(e.Samples)-1].Run
	if last == nil || last.High < floor || last.High > ceiling || last.Max < last.High || last.Max > ceiling {
		return
	}
	high, hard = last.High, last.Max
	var tail int64
	lastOOM := -1
	for i, s := range e.Samples {
		tail = larger(tail, s.Bytes)
		if s.OOM {
			lastOOM = i
		}
	}
	target := bound(grow(tail, 4096, ceiling), floor, ceiling)
	guard := grow(tail, larger(tail/2, 32<<20), ceiling)
	// An OOM remains a ceiling barrier across stale in-flight completions. Only
	// four successful runs actually using the restored ceiling can clear it.
	restored := 0
	if lastOOM >= 0 {
		for _, s := range e.Samples[lastOOM+1:] {
			r := s.Run
			if r != nil && r.Success && !r.OOM && r.Peak > 0 && r.Max == ceiling {
				restored++
			} else {
				restored = 0
			}
		}
		if restored < 4 {
			return bound(larger(target, grow(high, high/2, ceiling)), floor, ceiling), ceiling
		}
	}
	high = larger(high, target)
	hard = bound(larger(hard, guard), high, ceiling)
	stable, contacts := 0, 0
	matching := true
	for i := len(e.Samples) - 1; i >= 0; i-- {
		r := e.Samples[i].Run
		if r == nil || !r.Success || r.OOM || r.Peak <= 0 || r.Peak > r.Max || r.Max != last.Max {
			break
		}
		if matching && r.High == last.High {
			stable++
		} else {
			matching = false
		}
		distance := r.High - r.Peak
		if r.HighHit || (distance >= 0 && (r.High == floor || distance <= larger(4096, r.Peak/16))) {
			contacts++
		}
	}
	if high != last.High || hard != last.Max {
		return
	}
	if stable >= 3 && high > target {
		high = larger(target, high-larger(high/8, 1))
	}
	if contacts >= 4 && hard > larger(high, guard) {
		hard = larger(larger(high, guard), hard-larger(hard/8, 1))
	}
	return
}
