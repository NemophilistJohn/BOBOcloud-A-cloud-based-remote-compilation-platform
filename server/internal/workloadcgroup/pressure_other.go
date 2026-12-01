//go:build !linux

package workloadcgroup

import "context"

func WatchPressure(context.Context, PressureOptions, func(bool)) (func(), error) {
	return func() {}, nil
}
