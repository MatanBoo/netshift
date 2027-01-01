//go:build !linux

package route

func HasGlobalIPv6() bool { return true }
