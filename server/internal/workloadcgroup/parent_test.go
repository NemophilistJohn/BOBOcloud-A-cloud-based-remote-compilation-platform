package workloadcgroup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestUnconfiguredIsStaticAndRejectsLeaf(t *testing.T) {
	if err := Configure(context.Background(), "", 100); err == nil {
		t.Fatal("missing parent accepted")
	}
	if Enabled() || len(DockerArgs()) != 0 {
		t.Fatal("unconfigured parent attaches containers")
	}
	if _, known := CurrentChargedUsage(); known {
		t.Fatal("unconfigured parent grants resident credit")
	}
	if VerifyLeaf(t.TempDir()) == nil {
		t.Fatal("unconfigured leaf accepted")
	}
}
func TestVerifyLeafEnforcesLocationAndUnchangedKernelBudget(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "cgroup.subtree_control"), []byte("memory"), 0600)
	leaf := filepath.Join(root, "docker-job")
	if err := os.Mkdir(leaf, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "memory.max"), []byte("1000"), 0600); err != nil {
		t.Fatal(err)
	}
	state.Lock()
	state.root, state.argument, state.budget = root, "/test", 1000
	state.Unlock()
	t.Cleanup(func() { state.Lock(); state.root, state.argument, state.budget = "", "", 0; state.Unlock() })
	if err := VerifyLeaf(leaf); err != nil {
		t.Fatal(err)
	}
	if err := VerifyLeaf(root); err == nil {
		t.Fatal("parent accepted as leaf")
	}
	if err := VerifyLeaf(t.TempDir()); err == nil {
		t.Fatal("escaped leaf accepted")
	}
	if err := os.WriteFile(filepath.Join(root, "memory.max"), []byte("2000"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyLeaf(leaf); err == nil {
		t.Fatal("changed kernel budget accepted")
	}
	if _, known := CurrentChargedUsage(); known {
		t.Fatal("changed kernel budget grants credit")
	}
}
func TestChargedLeafCreditsCappedResidentOnlyUntilUnregistered(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "cgroup.subtree_control"), []byte("memory"), 0600)
	leaf := filepath.Join(root, "charged")
	os.Mkdir(leaf, 0700)
	os.WriteFile(filepath.Join(root, "memory.max"), []byte("1000"), 0600)
	os.WriteFile(filepath.Join(leaf, "memory.current"), []byte("700"), 0600)
	state.Lock()
	state.root, state.argument, state.budget = root, "/test", 1000
	state.Unlock()
	t.Cleanup(func() { state.Lock(); state.root, state.argument, state.budget = "", "", 0; state.Unlock() })
	stop, err := TrackLeaf(leaf, 400)
	if err != nil {
		t.Fatal(err)
	}
	if got, known := CurrentChargedUsage(); !known || got != 400 {
		t.Fatalf("uncapped credit %d %v", got, known)
	}
	stop()
	stop()
	if got, known := CurrentChargedUsage(); !known || got != 0 {
		t.Fatalf("released credit %d %v", got, known)
	}
}
