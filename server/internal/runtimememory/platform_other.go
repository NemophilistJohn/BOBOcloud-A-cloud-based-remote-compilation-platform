//go:build !linux

package runtimememory

func startPlatform(_, _ string, _ Lease) (func(), error) { return func() {}, nil }
