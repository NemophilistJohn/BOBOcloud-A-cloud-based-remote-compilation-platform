package memoryhistory

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPersistentBoundsPrivacyAndExpiry(t *testing.T) {
	now := time.Now()
	path := filepath.Join(t.TempDir(), "history.json")
	opts := Options{MaxKeys: 2, SamplesPerKey: 3, TTL: time.Hour, Now: func() time.Time { return now }}
	h, err := Open(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		h.Observe("private-project-source", "python", int64(100+i)<<20, false)
	}
	if len(h.entries[hash("private-project-source")].Samples) != 3 {
		t.Fatal("sample ring unbounded")
	}
	h.Observe("second", "go", 200<<20, false)
	h.Observe("third", "node", 300<<20, false)
	if len(h.entries) != 2 {
		t.Fatal("cardinality unbounded")
	}
	want := h.Estimate("third", "node")
	if err = h.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "private") || strings.Contains(string(b), "python") || strings.Contains(string(b), "node") {
		t.Fatal("raw metadata persisted")
	}
	h, err = Open(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if got := h.Estimate("third", "node"); got != want {
		t.Fatalf("round trip %d != %d", got, want)
	}
	now = now.Add(2 * time.Hour)
	if h.Estimate("third", "node") != 0 {
		t.Fatal("expired sample retained")
	}
}
func TestClassPriorShrinkageRecencyAndOOM(t *testing.T) {
	now := time.Now()
	h, err := Open("", Options{Now: func() time.Time { return now }, HalfLife: time.Minute, ClassPriors: map[string]int64{"python": 128 << 20}})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if h.Estimate("new", "python") != 128<<20 {
		t.Fatal("missing class prior")
	}
	if h.Estimate("new", "unknown") != 0 {
		t.Fatal("unexpected evidence")
	}
	h.Observe("oom", "go", 200<<20, true)
	if h.Estimate("oom", "go") < 300<<20 {
		t.Fatal("OOM interpreted as successful peak")
	}
	if h.Estimate("another", "go") < 300<<20 {
		t.Fatal("class evidence not shared")
	}
	h.Observe("aged", "rust", 1000<<20, false)
	now = now.Add(time.Hour)
	h.Observe("aged", "rust", 100<<20, false)
	if h.Estimate("aged", "rust") != 100<<20 {
		t.Fatal("old sample not decayed")
	}
	h.Observe("tiny", "python", 16<<20, false)
	if h.Estimate("tiny", "python") != 128<<20 {
		t.Fatal("sparse estimate lost prior")
	}
}
func TestBoundedSnapshotAndConcurrentClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 1025)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path, Options{MaxSnapshotBytes: 1024}); err == nil {
		t.Fatal("oversized snapshot accepted")
	}
	h, err := Open("", Options{})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				h.Observe("key", "class", 100<<20, false)
				h.Estimate("key", "class")
			}
			if err := h.Close(); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}
