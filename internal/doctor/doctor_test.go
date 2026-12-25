package doctor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/rpfilter"
)

func TestDoctorPassWarnFailAndExitCode(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("interfaces: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	pass := Run(Input{
		ConfigPath:      cfg,
		SocketPath:      filepath.Join(dir, "netshift.sock"),
		DaemonReachable: true,
		Status: api.Status{
			Active:    "eth0",
			WebListen: "127.0.0.1:8080",
			Interfaces: []api.InterfaceStatus{
				{Name: "eth0", LinkUp: true, HasIP: true, HasGateway: true, State: "up"},
				{Name: "usb0", LinkUp: true, HasIP: true, HasGateway: true, State: "up"},
			},
			VPN:            api.VPNStatus{Mode: "auto"},
			DNS:            api.DNSStatus{Mode: "auto", Backend: "systemd-resolved", Healthy: true},
			NetworkManager: api.NetworkManagerStatus{Mode: "auto"},
			Conntrack:      api.ConntrackStatus{Mode: "auto", Available: true},
			IPv6:           api.IPv6Status{Mode: "auto", Available: false},
		},
		RPFilter: rpfilter.Status{
			Mode: "auto", All: 2, Healthy: true,
			Interfaces: []rpfilter.InterfaceStatus{{Name: "eth0", Value: 2, Effective: 2}, {Name: "usb0", Value: 2, Effective: 2}},
		},
	})
	if !pass.OK || pass.Failed != 0 {
		t.Fatalf("expected pass report: %+v", pass)
	}
	if ExitCode(pass) != 0 {
		t.Fatalf("exit=%d", ExitCode(pass))
	}

	fail := Run(Input{
		ConfigPath:      cfg,
		DaemonReachable: false,
		DaemonError:     "connection refused",
		RPFilter: rpfilter.Status{
			Mode: "off", All: 1,
			Interfaces: []rpfilter.InterfaceStatus{{Name: "eth0", Value: 1, Effective: 1}},
		},
	})
	if fail.OK || fail.Failed == 0 {
		t.Fatalf("expected FAIL checks: %+v", fail)
	}
	if ExitCode(fail) == 0 {
		t.Fatal("FAIL checks must use a non-zero exit code")
	}
	foundRP := false
	foundDaemon := false
	for _, c := range fail.Checks {
		if c.ID == "rp_filter" {
			foundRP = true
			if c.Status != Fail {
				t.Fatalf("rp_filter status=%s", c.Status)
			}
			if c.Hint == "" {
				t.Fatal("strict rp_filter needs a fix hint")
			}
		}
		if c.ID == "daemon" && c.Status != Fail {
			t.Fatalf("daemon status=%s", c.Status)
		}
		if c.ID == "daemon" {
			foundDaemon = true
		}
	}
	if !foundRP || !foundDaemon {
		t.Fatalf("missing checks: %+v", fail.Checks)
	}

	if err := os.Chmod(cfg, 0o644); err != nil {
		t.Fatal(err)
	}
	perm := Run(Input{ConfigPath: cfg, DaemonReachable: true, Status: api.Status{
		Interfaces: []api.InterfaceStatus{{Name: "eth0", LinkUp: true, HasIP: true, HasGateway: true, State: "up"}},
		Active:     "eth0",
	}})
	if perm.Failed == 0 {
		t.Fatal("0644 config must FAIL the permissions check")
	}
}

func TestDoctorFirewallWarnsWhenWebUIExposed(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep := Run(Input{
		ConfigPath:      cfg,
		DaemonReachable: true,
		Status: api.Status{
			Active:     "eth0",
			WebListen:  "0.0.0.0:8085",
			Interfaces: []api.InterfaceStatus{{Name: "eth0", LinkUp: true, HasIP: true, HasGateway: true, State: "up"}},
		},
		RPFilter: rpfilter.Status{All: 2, Interfaces: []rpfilter.InterfaceStatus{{Name: "eth0", Value: 2, Effective: 2}}},
		Firewall: FirewallReport{Active: []string{"ufw"}, Details: []string{"ufw is active"}},
	})
	found := false
	for _, c := range rep.Checks {
		if c.ID == "firewall" {
			found = true
			if c.Status != Warn {
				t.Fatalf("firewall status=%s detail=%s", c.Status, c.Detail)
			}
			if c.Hint == "" {
				t.Fatal("exposed Web UI needs a firewall hint")
			}
		}
	}
	if !found {
		t.Fatal("missing firewall check")
	}
	if ExitCode(rep) != 0 {
		t.Fatal("WARN-only reports must exit 0")
	}
}

func TestDetectFirewallReadOnly(t *testing.T) {
	run := Runner{
		LookPath: func(name string) (string, error) {
			switch name {
			case "ufw", "nft", "iptables":
				return "/usr/sbin/" + name, nil
			default:
				return "", os.ErrNotExist
			}
		},
		Run: func(_ context.Context, name string, args ...string) (string, int, error) {
			switch name {
			case "ufw":
				return "Status: active\n", 0, nil
			case "nft":
				return "table inet filter\n", 0, nil
			case "iptables":
				return "-P INPUT ACCEPT\n-A INPUT -j ACCEPT\n", 0, nil
			default:
				return "", 1, nil
			}
		},
	}
	got := DetectFirewall(run)
	if len(got.Active) < 2 {
		t.Fatalf("active=%v details=%v", got.Active, got.Details)
	}
	seen := map[string]bool{}
	for _, name := range got.Active {
		seen[name] = true
	}
	if !seen["ufw"] || !seen["nftables"] || !seen["iptables"] {
		t.Fatalf("active=%v", got.Active)
	}
}

func TestDetectFirewallInactive(t *testing.T) {
	run := Runner{
		LookPath: func(name string) (string, error) {
			if name == "ufw" {
				return "/usr/sbin/ufw", nil
			}
			return "", os.ErrNotExist
		},
		Run: func(context.Context, string, ...string) (string, int, error) {
			return "Status: inactive\n", 0, nil
		},
	}
	got := DetectFirewall(run)
	if len(got.Active) != 0 {
		t.Fatalf("inactive ufw should not count as active: %+v", got)
	}
}

func TestWANStandbyWarns(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	_ = os.WriteFile(cfg, []byte("x"), 0o600)
	rep := Run(Input{
		ConfigPath:      cfg,
		DaemonReachable: true,
		Status: api.Status{
			Active: "eth0",
			Interfaces: []api.InterfaceStatus{
				{Name: "eth0", LinkUp: true, HasIP: true, HasGateway: true, State: "up"},
				{Name: "usb0", LinkUp: false, State: "down"},
			},
		},
		RPFilter: rpfilter.Status{All: 2, Interfaces: []rpfilter.InterfaceStatus{{Name: "eth0", Value: 2, Effective: 2}}},
	})
	for _, c := range rep.Checks {
		if c.ID == "wan" && c.Status != Warn {
			t.Fatalf("standby down should WARN, got %+v", c)
		}
	}
}

func TestWANStandbyDownWithProbeFailureWarns(t *testing.T) {
	c := checkWANs(Input{
		DaemonReachable: true,
		Status: api.Status{
			Active: "eth0",
			Interfaces: []api.InterfaceStatus{
				{Name: "eth0", LinkUp: true, HasIP: true, HasGateway: true, State: "up"},
				{Name: "usb0", LinkUp: true, HasIP: true, HasGateway: true, State: "down", LossPct: 100},
			},
		},
	})
	if c.Status != Warn {
		t.Fatalf("standby down with link/IP/gateway should WARN, got %+v", c)
	}
	if !strings.Contains(c.Hint, "upstream probes are failing") || !strings.Contains(c.Hint, "loss_pct=100") {
		t.Fatalf("standby probe failure hint should mention probes and loss, got %+v", c)
	}
}

func TestWANStandbyDegradedWarns(t *testing.T) {
	c := checkWANs(Input{
		DaemonReachable: true,
		Status: api.Status{
			Active: "eth0",
			Interfaces: []api.InterfaceStatus{
				{Name: "eth0", LinkUp: true, HasIP: true, HasGateway: true, State: "up"},
				{Name: "usb0", LinkUp: true, HasIP: true, HasGateway: true, State: "degraded", LossPct: 50},
			},
		},
	})
	if c.Status != Warn {
		t.Fatalf("standby degraded should WARN, got %+v", c)
	}
	if !strings.Contains(c.Hint, "upstream probes are failing") {
		t.Fatalf("standby degraded hint should mention upstream probes, got %+v", c)
	}
}

func TestWANStandbyMissingIPOrGatewayWarns(t *testing.T) {
	c := checkWANs(Input{
		DaemonReachable: true,
		Status: api.Status{
			Active: "eth0",
			Interfaces: []api.InterfaceStatus{
				{Name: "eth0", LinkUp: true, HasIP: true, HasGateway: true, State: "up"},
				{Name: "usb0", LinkUp: true, HasIP: false, HasGateway: false, State: "up"},
			},
		},
	})
	if c.Status != Warn {
		t.Fatalf("standby missing IP/gateway should WARN, got %+v", c)
	}
	if c.Hint != "Bring the backup link up and confirm it has an IPv4 address and gateway." {
		t.Fatalf("standby missing IP/gateway should use link/IP hint, got %+v", c)
	}
}

func TestRPFilterDisabledIsPass(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep := Run(Input{
		ConfigPath:      cfg,
		DaemonReachable: true,
		Status: api.Status{
			Active:     "eth0",
			WebListen:  "127.0.0.1:8080",
			Interfaces: []api.InterfaceStatus{{Name: "eth0", LinkUp: true, HasIP: true, HasGateway: true, State: "up"}},
		},
		RPFilter: rpfilter.Status{
			Mode: "off", All: 0, Healthy: true,
			Interfaces: []rpfilter.InterfaceStatus{{Name: "eth0", Value: 0, Effective: 0}},
		},
	})
	for _, c := range rep.Checks {
		if c.ID == "rp_filter" && c.Status != Pass {
			t.Fatalf("effective rp_filter=0 should PASS, got %+v", c)
		}
	}
}

func TestConfigStatUsesInjectedFS(t *testing.T) {
	rep := Run(Input{
		ConfigPath:      "/missing/config.yaml",
		DaemonReachable: true,
		Stat: func(string) (os.FileInfo, error) {
			return nil, os.ErrNotExist
		},
		Status: api.Status{Interfaces: []api.InterfaceStatus{{Name: "eth0", LinkUp: true, HasIP: true, HasGateway: true, State: "up"}}, Active: "eth0"},
	})
	if ExitCode(rep) == 0 {
		t.Fatal("missing config must fail")
	}
}
