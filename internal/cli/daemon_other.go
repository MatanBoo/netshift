//go:build !linux

package cli

import (
	"fmt"
	"os"
)

func cmdDaemon(args []string) int {
	fmt.Fprintln(os.Stderr, "netshift daemon is supported on Linux only")
	return 1
}
