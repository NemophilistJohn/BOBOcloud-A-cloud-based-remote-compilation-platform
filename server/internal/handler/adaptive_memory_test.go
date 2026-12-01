package handler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bobocloud-server/internal/config"
	"bobocloud-server/internal/model"
	"bobocloud-server/internal/resourcecontrol"
	"bobocloud-server/internal/resourcegovernor"
)

func TestSourceMemoryHintBoundedAndStable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.py")
	classify := func(content string) (int64, string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		return sourceMemoryHint(f)
	}
	bytes, first := classify("import numpy as np\nprint(1)")
	if bytes != 256<<20 || first != "numpy:small" {
		t.Fatalf("unexpected numpy hint: %d %s", bytes, first)
	}
	_, second := classify("import numpy as np\nprint(2)")
	if first != second {
		t.Fatal("routine edit fragmented history")
	}
	bytes, kind := classify(strings.Repeat(" ", 8<<10) + "import numpy\n")
	if bytes != 0 || kind != "plain:medium" {
		t.Fatal("read beyond prefix bound")
	}
	bytes, kind = classify("#include <Eigen/Dense>\n")
	if bytes != 512<<20 || kind != "eigen:small" {
		t.Fatal("missing Eigen hint")
	}
	for _, text := range []string{"# import numpy\n", "print('import numpy')\n", "import numpyx\n", "// #include <Eigen/Dense>\n"} {
		if n, _ := classify(text); n != 0 {
			t.Fatal("comment/string false positive")
		}
	}
}

func TestAdaptiveMemoryAdmissionScopeCeilingAndRollback(t *testing.T) {
	cfg := config.Default()
	cfg.ResourceGovernance.AdaptiveMemoryEnabled = true
	base := resourcecontrol.Admission{Workload: resourcecontrol.WorkloadRun, OwnerID: "alice", ScopeID: "project", Minimum: resourcegovernor.Resources{MemoryBytes: 1 << 30}}
	sess := &model.RunSession{Runtime: "rust:1.82", MemoryHintBytes: 8 << 30, MemorySourceFingerprint: "plain:small", CompileArgs: []string{"-j8"}}
	apply := func(a resourcecontrol.Admission, docker bool) *resourcecontrol.Admission {
		adaptiveMemoryAdmission(cfg, docker, "512m", sess, "rust:1.82", "rust", "rust:1.82")(&a)
		return &a
	}
	a := apply(base, true)
	if a.MemoryCeilingBytes != 1<<30 || a.MemoryMinimumBytes != 1<<30 {
		t.Fatal("compiler floor/hint ceiling mismatch")
	}
	if len(a.MemoryKey) != 64 || strings.Contains(a.MemoryKey, "alice") {
		t.Fatal("unsafe memory key")
	}
	b := base
	b.OwnerID = "bob"
	if apply(b, true).MemoryKey == a.MemoryKey {
		t.Fatal("cross-user history collision")
	}
	b = base
	b.ScopeID = "other"
	if apply(b, true).MemoryKey == a.MemoryKey {
		t.Fatal("cross-project history collision")
	}
	if apply(base, false).MemoryCeilingBytes != 0 {
		t.Fatal("local execution became adaptive")
	}
	oldKey := a.MemoryKey
	sess.FilePath = "another.rs"
	if apply(base, true).MemoryKey == oldKey {
		t.Fatal("entry identity omitted")
	}
	oldKey = apply(base, true).MemoryKey
	sess.BuildTarget = "linux-arm64"
	if apply(base, true).MemoryKey == oldKey {
		t.Fatal("build target identity omitted")
	}
	oldClass := apply(base, true).MemoryClass
	sess.CompileArgs = []string{"-j2"}
	if apply(base, true).MemoryClass == oldClass {
		t.Fatal("parallelism class omitted")
	}
	plain := base
	plain.Minimum.MemoryBytes = 0
	cfg.ResourceGovernance.Workloads["run"] = config.ResourceProfileConfig{MemoryMB: 128}
	sess.MemoryHintBytes = 0
	if got := apply(plain, true).MemoryMinimumBytes; got != 128_000_000 {
		t.Fatalf("explicit profile minimum lost: %d", got)
	}
	cfg.ResourceGovernance.Workloads["run"] = config.ResourceProfileConfig{MemoryMB: 999999999999}
	if a := apply(plain, true); a.MemoryMinimumBytes != a.MemoryCeilingBytes {
		t.Fatal("explicit minimum not clamped safely")
	}
	cfg.ResourceGovernance.AdaptiveMemoryEnabled = false
	if apply(base, true).MemoryCeilingBytes != 0 {
		t.Fatal("rollback ignored")
	}
	lspAdmission := base
	lspAdmission.Workload = resourcecontrol.WorkloadLSP
	adaptiveMemoryAdmission(cfg, true, "384m", nil, "rust:1.82", "rust", "rust:1.82")(&lspAdmission)
	if lspAdmission.Minimum.MemoryBytes != 1<<30 {
		t.Fatal("static LSP floor changed")
	}
	cfg.ResourceGovernance.AdaptiveMemoryEnabled = true
	adaptiveMemoryAdmission(cfg, true, "384m", nil, "rust:1.82", "rust", "rust:1.82")(&lspAdmission)
	if lspAdmission.Minimum.MemoryBytes != 0 || lspAdmission.MemoryCeilingBytes != 384<<20 {
		t.Fatal("adaptive LSP inherited compiler ceiling")
	}
}

func TestParallelismFingerprintRecognizesOnlyKnownTools(t *testing.T) {
	sess := &model.RunSession{Task: &model.TaskExecution{Steps: []model.TaskStep{{Argv: []string{"python", "-j64"}}}}}
	if parallelismFingerprint(sess) != "1" {
		t.Fatal("unknown tool arguments interpreted")
	}
	sess.Task.Steps[0].Argv = []string{"cargo", "build", "--jobs=8"}
	if parallelismFingerprint(sess) != "8" {
		t.Fatal("cargo jobs missed")
	}
	sess.Task.Steps[0].Argv = []string{"make", "-j999999"}
	if parallelismFingerprint(sess) != "16+" {
		t.Fatal("parallelism unbounded")
	}
}
