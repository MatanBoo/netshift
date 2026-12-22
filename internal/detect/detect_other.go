//go:build !linux

package detect

func Interfaces() Result { return fallback() }
