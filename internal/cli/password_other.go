//go:build !linux

package cli

import "fmt"

func readPassword(string) (string, error) {
	return "", fmt.Errorf("interactive password entry is supported on Linux only; use --password-stdin")
}
