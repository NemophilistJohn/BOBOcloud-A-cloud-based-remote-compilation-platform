package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"bobocloud-server/internal/config"
	"bobocloud-server/internal/model"
	"bobocloud-server/internal/resourcecontrol"
	"bobocloud-server/internal/resourceunit"
)

var numpyMemoryImport = regexp.MustCompile(`(?m)^\s*(?:import\s+numpy(?:\s|\.|,|$)|from\s+numpy(?:\.|\s))`)
var eigenMemoryImport = regexp.MustCompile(`(?m)^\s*#\s*include\s*[<"]eigen/`)

// Source classification reads only a bounded prefix through the already
// authenticated, symlink-safe entry handle. No source text or content hash is
// retained; ordinary edits in the same size bin share history.
func sourceMemoryHint(entry *os.File) (int64, string) {
	const prefixLimit = 8 << 10
	prefix, _ := io.ReadAll(io.LimitReader(entry, prefixLimit))
	bin := "small"
	if info, err := entry.Stat(); err == nil {
		if info.Size() > 64<<10 {
			bin = "large"
		} else if info.Size() > 8<<10 {
			bin = "medium"
		}
	}
	text := strings.ToLower(string(prefix))
	kind := "plain"
	var hint int64
	if numpyMemoryImport.MatchString(text) {
		kind = "numpy"
		hint = 256 << 20
	}
	if eigenMemoryImport.MatchString(text) {
		kind = "eigen"
		hint = 512 << 20
	}
	return hint, kind + ":" + bin
}

func parallelismFingerprint(sess *model.RunSession) string {
	if sess == nil {
		return "default"
	}
	jobs := 1
	inspect := func(argv []string) {
		if len(argv) == 0 {
			return
		}
		tool := strings.ToLower(filepath.Base(argv[0]))
		switch tool {
		case "make", "gmake", "ninja", "cargo", "go", "cmake":
		default:
			return
		}
		for i := 1; i < len(argv) && i < 128; i++ {
			arg := argv[i]
			value := ""
			if arg == "-j" || arg == "--jobs" || arg == "-p" || arg == "--parallel" {
				if i+1 < len(argv) {
					value = argv[i+1]
				} else {
					jobs = 64
				}
			} else {
				for _, flag := range []string{"--jobs=", "--parallel=", "-j", "-p"} {
					if strings.HasPrefix(arg, flag) {
						value = strings.TrimPrefix(arg, flag)
						break
					}
				}
			}
			if n, err := strconv.Atoi(value); err == nil && n > jobs {
				jobs = min(n, 64)
			}
		}
	}
	if sess.Task != nil {
		for i, step := range sess.Task.Steps {
			if i >= 128 {
				break
			}
			inspect(step.Argv)
		}
	}
	// Compile arguments belong to a compiler command; recognize only explicit
	// jobs flags, never arbitrary command/environment values.
	if strings.HasPrefix(sess.Runtime, "rust") {
		inspect(append([]string{"cargo"}, sess.CompileArgs...))
	} else if strings.HasPrefix(sess.Runtime, "go") {
		inspect(append([]string{"go"}, sess.CompileArgs...))
	}
	switch {
	case jobs >= 16:
		return "16+"
	case jobs >= 8:
		return "8"
	case jobs >= 4:
		return "4"
	case jobs >= 2:
		return "2"
	default:
		return "1"
	}
}

func adaptiveMemoryAdmission(cfg *config.Config, docker bool, limit string, sess *model.RunSession, runtimeID, language, image string) func(*resourcecontrol.Admission) {
	return func(a *resourcecontrol.Admission) {
		if cfg == nil || !cfg.ResourceGovernance.AdaptiveMemoryEnabled || !docker {
			return
		}
		ceiling, err := resourceunit.ParseBytes(limit)
		if err != nil || ceiling <= 0 {
			return
		}
		// Language servers are analyzers, not compilation workloads. Their
		// configured sandbox limit remains authoritative in adaptive mode.
		if a.Workload == resourcecontrol.WorkloadLSP {
			a.Minimum.MemoryBytes = 0
		}
		ceiling = max(ceiling, a.Minimum.MemoryBytes)
		floor := max(int64(32<<20), a.Minimum.MemoryBytes)
		if configured := cfg.ResourceGovernance.Workloads[a.Workload.String()].MemoryMB; configured > 0 {
			// Match builder.go's decimal MB conversion, without overflow.
			if configured > ceiling/1_000_000 {
				floor = ceiling
			} else {
				floor = max(floor, configured*1_000_000)
			}
		}
		source, jobs := "plain:small", "1"
		target := ""
		if sess != nil {
			source = sess.MemorySourceFingerprint
			jobs = parallelismFingerprint(sess)
			floor = max(floor, min(sess.MemoryHintBytes, ceiling))
			target = resourceScope(sess.FilePath, sess.BuildTarget)
			if sess.Task != nil {
				target = resourceScope("task", sess.Task.Label, sess.Task.Kind, sess.Task.Source)
			}
		}
		class := fmt.Sprintf("%d:%s:%s:%s:%s:%s", a.Workload, runtimeID, language, image, source, jobs)
		material := resourceScope(a.OwnerID, a.ScopeID, class, target)
		sum := sha256.Sum256([]byte(material))
		a.MemoryCeilingBytes = ceiling
		a.MemoryMinimumBytes = min(floor, ceiling)
		a.MemoryKey = hex.EncodeToString(sum[:])
		a.MemoryClass = class
	}
}
