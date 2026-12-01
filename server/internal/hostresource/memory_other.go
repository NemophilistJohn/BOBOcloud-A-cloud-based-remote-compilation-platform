//go:build !linux

package hostresource

// AvailableMemory is unsupported here; callers retain static reservations.
func AvailableMemory() (int64, bool) { return 0, false }

func AvailableMemoryWithCredit(string, int64) (int64, bool) { return 0, false }
