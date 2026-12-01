package workloadcgroup

import (
	"testing"
	"time"
)

func TestPressureHysteresisAndPhysicalHeadroom(t *testing.T) {
	for _, tt := range []struct {
		avg       float64
		available int64
		known     bool
		want      bool
	}{{3, 1000, true, true}, {0, 99, true, true}, {0, 100, true, false}, {0, 0, false, false}} {
		if got := pressureStillActive(tt.avg, tt.available, tt.known, 100); got != tt.want {
			t.Fatalf("%+v got %v", tt, got)
		}
	}
}
func TestPressureDefaultsBoundTrigger(t *testing.T) {
	o := (PressureOptions{Window: time.Nanosecond, Stall: time.Hour}).normalized()
	if o.Window != 2*time.Second || o.Stall != o.Window || o.Hold <= 0 {
		t.Fatal(o)
	}
}
