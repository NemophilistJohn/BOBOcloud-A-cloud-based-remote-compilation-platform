package memoryhistory

import (
	"path/filepath"
	"testing"
	"time"
)

func TestReverseLimitsAndRebound(t *testing.T) {
	h, _ := Open("", Options{})
	defer h.Close()
	const floor = 64 << 20
	const ceiling = 2 << 30
	hi, hard := h.Limits("key", "go", floor, ceiling)
	if hi != ceiling || hard != ceiling {
		t.Fatal("cold limits", hi, hard)
	}
	hi = 1 << 30
	for n := 0; n < 300; n++ {
		oldHi, oldHard := hi, hard
		h.ObserveRun("key", "go", Observation{Peak: 100 << 20, High: hi, Max: hard, Success: true})
		hi, hard = h.Limits("key", "go", floor, ceiling)
		if hi < floor || hard < hi || hi < oldHi-oldHi/8 || hard < oldHard-oldHard/8 {
			t.Fatal("unsafe decrease", hi, hard)
		}
	}
	if hi != (100<<20)+4096 || hard >= ceiling || hard < 150<<20 {
		t.Fatal("reverse path stalled or unsafe", hi, hard)
	}
	h.ObserveRun("key", "go", Observation{Peak: hard, High: hi, Max: hard, OOM: true})
	hi, hard = h.Limits("key", "go", floor, ceiling)
	if hi <= (100<<20)+4096 || hard != ceiling {
		t.Fatal("no immediate rebound", hi, hard)
	}
}

func TestUnverifiedAndChangedLimits(t *testing.T) {
	for _, bad := range []Observation{{Peak: 100 << 20}, {Success: true}, {Peak: 100 << 20, OOM: true}} {
		h, _ := Open("", Options{})
		for i := 0; i < 20; i++ {
			bad.High = 1 << 30
			bad.Max = 2 << 30
			h.ObserveRun("key", "go", bad)
		}
		hi, hard := h.Limits("key", "go", 256<<20, 2<<30)
		if hi < 1<<30 || hard != 2<<30 {
			t.Fatal("unverified decrease", hi, hard, bad)
		}
		h.Close()
	}
	h, _ := Open("", Options{})
	defer h.Close()
	for i := 0; i < 3; i++ {
		h.ObserveRun("key", "go", Observation{Peak: 100 << 20, High: 1 << 30, Max: 2 << 30, Success: true})
	}
	h.ObserveRun("key", "go", Observation{Peak: 100 << 20, High: 900 << 20, Max: 2 << 30, Success: true})
	hi, _ := h.Limits("key", "go", 256<<20, 2<<30)
	if hi != 900<<20 {
		t.Fatal("changed limits reused probe", hi)
	}
	_, hard := h.Limits("other", "go", 256<<20, 2<<30)
	if hard != 2<<30 {
		t.Fatal("class lowered hard")
	}
}

func TestRunHistoryPersistenceExpiryAndLegacy(t *testing.T) {
	now := time.Now()
	opts := Options{Now: func() time.Time { return now }, TTL: time.Hour, MaxKeys: 2}
	path := filepath.Join(t.TempDir(), "history.json")
	h, _ := Open(path, opts)
	for i := 0; i < 4; i++ {
		h.ObserveRun("key", "go", Observation{Peak: 100 << 20, High: 1 << 30, Max: 2 << 30, Success: true})
	}
	want, _ := h.Limits("key", "go", 256<<20, 2<<30)
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	h, err := Open(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	got, _ := h.Limits("key", "go", 256<<20, 2<<30)
	if got != want {
		t.Fatal("lost verified evidence")
	}
	h.Observe("key", "go", 100<<20, false)
	_, hard := h.Limits("key", "go", 256<<20, 2<<30)
	if hard != 2<<30 {
		t.Fatal("legacy authorized hard lowering")
	}
	now = now.Add(2 * time.Hour)
	hi, hard := h.Limits("key", "go", 256<<20, 2<<30)
	if hi != 2<<30 || hard != 2<<30 {
		t.Fatal("expired controller")
	}
	for _, key := range []string{"a", "b", "c"} {
		h.ObserveRun(key, "go", Observation{})
	}
	if len(h.entries) != 2 {
		t.Fatal("unbounded run history")
	}
}

func TestOOMStaleCompletionAndPolicyReset(t *testing.T) {
	now := time.Now()
	h, _ := Open("", Options{Now: func() time.Time { return now }})
	defer h.Close()
	const ceiling = 1 << 30
	h.Limits("k", "c", 32<<20, ceiling)
	h.ObserveRun("k", "c", Observation{Peak: 200 << 20, High: 100 << 20, Max: 256 << 20, OOM: true, StartedAt: now.Add(-time.Second).UnixNano()})
	for i := 0; i < 20; i++ {
		h.ObserveRun("k", "c", Observation{Peak: 10 << 20, High: 32 << 20, Max: 64 << 20, Success: true, StartedAt: now.Add(-time.Second).UnixNano()})
	}
	_, hard := h.Limits("k", "c", 32<<20, ceiling)
	if hard != ceiling {
		t.Fatal("stale completions erased OOM")
	}
	h.ObserveRun("new", "c", Observation{Peak: 10 << 20, High: 32 << 20, Max: 128 << 20, Success: true})
	h.Limits("new", "c", 32<<20, ceiling)
	_, hard = h.Limits("new", "c", 32<<20, 2*ceiling)
	if hard != 2*ceiling {
		t.Fatal("increased ceiling reused old reduction")
	}
}

func TestSuccessfulHighContactsLearnHard(t *testing.T) {
	h, _ := Open("", Options{})
	defer h.Close()
	const ceiling = 1 << 30
	for i := 0; i < 4; i++ {
		h.ObserveRun("k", "c", Observation{Peak: 100 << 20, High: 96 << 20, Max: ceiling, HighHit: true, Success: true})
	}
	hi, hard := h.Limits("k", "c", 32<<20, ceiling)
	// First raise high to measured peak+page; fresh contact probes then permit hard.
	for i := 0; i < 4; i++ {
		h.ObserveRun("k", "c", Observation{Peak: 100 << 20, High: hi, Max: hard, HighHit: true, Success: true})
	}
	_, got := h.Limits("k", "c", 32<<20, ceiling)
	if got >= ceiling {
		t.Fatal("successful contact reset all learning")
	}
}
