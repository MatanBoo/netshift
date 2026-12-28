package recovery

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRenewDHCPReportsCommandFailure(t *testing.T) {
	host := &LiveHost{
		Manager: func(string) string { return "NetworkManager" },
		LookPath: func(name string) (string, error) {
			if name == "nmcli" {
				return "/usr/bin/nmcli", nil
			}
			return "", errors.New("missing")
		},
		Run: func(ctx context.Context, name string, args ...string) error {
			return errors.New("device is not active")
		},
	}
	err := host.RenewDHCP("usb0")
	if err == nil {
		t.Fatal("failed DHCP renew must not report success")
	}
	if !strings.Contains(err.Error(), "usb0") || !strings.Contains(err.Error(), "device is not active") {
		t.Fatalf("error=%v", err)
	}
}

func TestRenewDHCPReportsMissingClient(t *testing.T) {
	host := &LiveHost{
		LookPath: func(string) (string, error) { return "", errors.New("missing") },
		Run: func(context.Context, string, ...string) error {
			t.Fatal("run should not be called")
			return nil
		},
	}
	err := host.RenewDHCP("usb0")
	if err == nil || !strings.Contains(err.Error(), "no DHCP client") {
		t.Fatalf("error=%v", err)
	}
}

func TestRenewDHCPSucceedsWhenCommandWorks(t *testing.T) {
	host := &LiveHost{
		Manager:  func(string) string { return "systemd-networkd" },
		LookPath: func(name string) (string, error) { return "/bin/" + name, nil },
		Run:      func(context.Context, string, ...string) error { return nil },
	}
	if err := host.RenewDHCP("eth0"); err != nil {
		t.Fatal(err)
	}
}
