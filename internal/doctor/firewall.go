package doctor

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// FirewallReport is a read-only snapshot of host firewalls.
type FirewallReport struct {
	Active  []string `json:"active"`
	Details []string `json:"details"`
}

// Runner abstracts command execution for firewall detection tests.
type Runner struct {
	LookPath func(string) (string, error)
	Run      func(ctx context.Context, name string, args ...string) (string, int, error)
}

func defaultRunner() Runner {
	return Runner{
		LookPath: exec.LookPath,
		Run: func(ctx context.Context, name string, args ...string) (string, int, error) {
			cmd := exec.CommandContext(ctx, name, args...)
			out, err := cmd.CombinedOutput()
			text := strings.TrimSpace(string(out))
			if err != nil {
				if ee, ok := err.(*exec.ExitError); ok {
					return text, ee.ExitCode(), nil
				}
				return text, -1, err
			}
			return text, 0, nil
		},
	}
}

// DetectFirewall reports active ufw, firewalld, nftables, and iptables using
// read-only commands. Missing tools are ignored.
func DetectFirewall(run Runner) FirewallReport {
	if run.LookPath == nil {
		run = defaultRunner()
	}
	if run.Run == nil {
		run.Run = defaultRunner().Run
	}
	rep := FirewallReport{Active: []string{}, Details: []string{}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if path, err := run.LookPath("ufw"); err == nil && path != "" {
		out, _, runErr := run.Run(ctx, "ufw", "status")
		if runErr == nil && strings.Contains(strings.ToLower(out), "status: active") {
			rep.Active = append(rep.Active, "ufw")
			rep.Details = append(rep.Details, "ufw is active")
		} else if runErr == nil {
			rep.Details = append(rep.Details, "ufw is installed but inactive")
		}
	}
	if path, err := run.LookPath("firewall-cmd"); err == nil && path != "" {
		out, code, runErr := run.Run(ctx, "firewall-cmd", "--state")
		if runErr == nil && (code == 0 || strings.Contains(strings.ToLower(out), "running")) {
			rep.Active = append(rep.Active, "firewalld")
			rep.Details = append(rep.Details, "firewalld is running")
		} else if runErr == nil {
			rep.Details = append(rep.Details, "firewalld is installed but not running")
		}
	}
	if path, err := run.LookPath("nft"); err == nil && path != "" {
		out, code, runErr := run.Run(ctx, "nft", "list", "tables")
		if runErr == nil && code == 0 && strings.TrimSpace(out) != "" {
			rep.Active = append(rep.Active, "nftables")
			rep.Details = append(rep.Details, "nftables has loaded tables")
		} else if runErr == nil {
			rep.Details = append(rep.Details, "nft is installed")
		}
	}
	if path, err := run.LookPath("iptables"); err == nil && path != "" {
		out, code, runErr := run.Run(ctx, "iptables", "-S")
		if runErr == nil && code == 0 && iptablesHasPolicy(out) {
			rep.Active = append(rep.Active, "iptables")
			rep.Details = append(rep.Details, "iptables has filter rules")
		} else if runErr == nil {
			rep.Details = append(rep.Details, "iptables is installed")
		}
	}
	return rep
}

func iptablesHasPolicy(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "-P ") && !strings.HasSuffix(line, " ACCEPT") {
			return true
		}
		if strings.HasPrefix(line, "-A ") {
			return true
		}
	}
	return false
}
