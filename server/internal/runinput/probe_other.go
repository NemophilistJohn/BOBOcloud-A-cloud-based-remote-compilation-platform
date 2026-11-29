//go:build !linux

package runinput

import "context"

// Other hosts still accept manual stdin and enforce their ordinary step budget.
func ProcessProbe(int) func(context.Context) bool { return func(context.Context) bool { return false } }
