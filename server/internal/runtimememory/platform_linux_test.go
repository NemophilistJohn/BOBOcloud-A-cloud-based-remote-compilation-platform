//go:build linux

package runtimememory

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLeafCounters(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "events")
	if e := os.WriteFile(p, []byte("high 2\noom 1\noom_kill 3\n"), 0600); e != nil {
		t.Fatal(e)
	}
	f, e := os.Open(p)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	h, o, e := eventCounts(f)
	if e != nil || h != 2 || o != 1 {
		t.Fatalf("%d %d %v", h, o, e)
	}
}

// An ancestor-selected kill increments oom_kill at the leaf without a local
// oom allocation failure. It must not poison this workload prediction key.
func TestAncestorKillDoesNotCountAsLeafOOM(t *testing.T) {
	p := filepath.Join(t.TempDir(), "events")
	if e := os.WriteFile(p, []byte("high 0\noom 0\noom_kill 1\n"), 0600); e != nil {
		t.Fatal(e)
	}
	f, e := os.Open(p)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	_, oom, e := eventCounts(f)
	if e != nil || oom != 0 {
		t.Fatalf("oom=%d error=%v", oom, e)
	}
}
