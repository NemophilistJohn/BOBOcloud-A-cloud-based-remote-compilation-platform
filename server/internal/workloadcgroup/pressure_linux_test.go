//go:build linux

package workloadcgroup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPressureParsing(t *testing.T) {
	for _, tt := range []struct {
		raw  string
		want float64
		fail bool
	}{{"some avg10=3.75 avg60=1 total=200\nfull avg10=0.00 total=0\n", 3.75, false}, {"full avg10=1.0 total=1\n", 0, true}, {"some avg10=bad\n", 0, true}} {
		p := filepath.Join(t.TempDir(), "pressure")
		if e := os.WriteFile(p, []byte(tt.raw), 0600); e != nil {
			t.Fatal(e)
		}
		f, e := os.Open(p)
		if e != nil {
			t.Fatal(e)
		}
		n, e := pressureAvg(f)
		f.Close()
		if (e != nil) != tt.fail || !tt.fail && n != tt.want {
			t.Fatalf("%q %v %v", tt.raw, n, e)
		}
	}
}
