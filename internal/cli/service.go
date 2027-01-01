package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func cmdService(args []string) int {
	action := "status"
	if len(args) > 0 {
		action = strings.ToLower(strings.TrimSpace(args[0]))
	}
	switch action {
	case "status", "":
		return serviceStatus()
	case "start", "enable":
		return serviceSystemctl("enable", "--now", "netshift.service")
	case "stop":
		return serviceSystemctl("stop", "netshift.service")
	case "restart":
		return serviceSystemctl("restart", "netshift.service")
	case "desktop-defaults":
		return applyDesktopDefaults()
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift service [status|start|stop|restart|desktop-defaults]")
		return 2
	}
}

func serviceStatus() int {
	if _, err := exec.LookPath("systemctl"); err != nil {
		fmt.Fprintln(os.Stderr, "systemctl is not available")
		return 1
	}
	cmd := exec.Command("systemctl", "status", "--no-pager", "netshift.service")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return exit.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	return 0
}

func serviceSystemctl(args ...string) int {
	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "netshift service start/stop/restart must be run as root (sudo netshift service start)")
		return 1
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		fmt.Fprintln(os.Stderr, "systemctl is not available")
		return 1
	}
	cmd := exec.Command("systemctl", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "systemctl %s: %v\n", strings.Join(args, " "), err)
		return 1
	}
	if len(args) > 0 && (args[0] == "enable" || args[0] == "restart") {
		fmt.Println("netshift.service is running")
	}
	return 0
}

func applyDesktopDefaults() int {
	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "netshift service desktop-defaults must be run as root")
		return 1
	}
	candidates := []string{
		"/usr/libexec/netshift/apply-desktop-defaults",
		"/usr/lib/netshift/apply-desktop-defaults",
	}
	for _, path := range candidates {
		if _, err := os.Stat(path); err == nil {
			cmd := exec.Command(path)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				fmt.Fprintf(os.Stderr, "%v\n", err)
				return 1
			}
			return 0
		}
	}
	fmt.Fprintln(os.Stderr, "apply-desktop-defaults is not installed (install netshift-desktop)")
	return 1
}
