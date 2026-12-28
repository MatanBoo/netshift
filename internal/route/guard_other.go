//go:build !linux

package route

func HasIPv4Default() bool { return true }

func EnsureHostDefault(specs ...Spec) error { return nil }
