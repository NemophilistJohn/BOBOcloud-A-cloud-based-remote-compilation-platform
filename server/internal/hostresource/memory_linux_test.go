//go:build linux

package hostresource

import "testing"

func TestParseAvailableMemoryDistinguishesExhaustionFromUnknown(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		want  int64
		known bool
	}{
		{"MemTotal: 10000 kB\nMemAvailable: 4096 kB\n", 4194304, true},
		{"MemAvailable: 0 kB", 0, true},
		{"MemAvailable: -1 kB", 0, false},
		{"MemTotal: 10000 kB", 0, false},
	} {
		got, known := parseAvailableMemory(tc.raw)
		if got != tc.want || known != tc.known {
			t.Fatalf("parse %q = (%d,%v), want (%d,%v)", tc.raw, got, known, tc.want, tc.known)
		}
	}
}
