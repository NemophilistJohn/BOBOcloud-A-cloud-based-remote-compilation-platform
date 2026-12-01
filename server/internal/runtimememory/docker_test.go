package runtimememory

import (
	"context"
	"testing"
)

type fakeLease struct{ observations int }

func (*fakeLease) InitialMemoryBytes() int64         { return 67108864 }
func (*fakeLease) InitialHighBytes() int64           { return 33554432 }
func (l *fakeLease) ObserveMemory(int64, bool, bool) { l.observations++ }
func TestStartupRejectsUnchargedHardCap(t *testing.T) {
	for _, out := range []string{"0 1", "33554432 1", "invalid"} {
		if _, e := StartChecked("id", &fakeLease{}, func(context.Context, ...string) ([]byte, error) { return []byte(out), nil }); e == nil {
			t.Fatalf("accepted %q", out)
		}
	}
}
func TestMissingTelemetryNeverLearns(t *testing.T) {
	l := &fakeLease{}
	stop, e := StartChecked("id", l, func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] != "inspect" {
			t.Fatal(args)
		}
		return []byte("67108864 0"), nil
	})
	if e != nil {
		t.Fatal(e)
	}
	stop()
	stop()
	if l.observations != 0 {
		t.Fatal("learned absent telemetry")
	}
}
