//go:build linux

package hostresource

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// AvailableMemory checks host pressure even when this service cgroup does not
// include sibling Docker containers, and also checks every effective ancestor.
func AvailableMemory() (int64, bool) { return AvailableMemoryWithCredit("", 0) }

// AvailableMemoryWithCredit credits charged workload RSS only in constraints
// whose hierarchy includes that workload parent, never a sibling service cap.
func AvailableMemoryWithCredit(workloadParent string, resident int64) (int64, bool) {
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	available, known := parseAvailableMemory(string(raw))
	if known {
		available += max(0, resident)
	}
	controllers, unified := currentCgroups()
	mounts := currentCgroupMounts()
	roots := cgroupCandidateRoots(mounts, "cgroup2", "", unified)
	limitName, usedName := "memory.max", "memory.current"
	if unified == "" {
		roots = cgroupCandidateRoots(mounts, "cgroup", "memory", controllers["memory"])
		limitName, usedName = "memory.limit_in_bytes", "memory.usage_in_bytes"
	}
	for _, root := range roots {
		limitRaw, limitErr := os.ReadFile(filepath.Join(root, limitName))
		if limitErr != nil {
			continue
		}
		limit := boundedCgroupValue(string(limitRaw))
		if limit == 0 {
			continue
		}
		usedRaw, usedErr := os.ReadFile(filepath.Join(root, usedName))
		used, parseErr := strconv.ParseInt(strings.TrimSpace(string(usedRaw)), 10, 64)
		if usedErr != nil || parseErr != nil || used < 0 {
			return 0, true
		}
		headroom := max(0, limit-used)
		relative, relativeErr := filepath.Rel(root, workloadParent)
		if workloadParent != "" && relativeErr == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			headroom += max(0, resident)
		}
		if !known || headroom < available {
			available = headroom
			known = true
		}
	}
	return available, known
}

func parseAvailableMemory(raw string) (int64, bool) {
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "MemAvailable:" {
			continue
		}
		kb, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil || kb < 0 {
			return 0, false
		}
		return saturatingPositiveProduct(kb, 1024), true
	}
	return 0, false
}
