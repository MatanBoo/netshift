package netmgr

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInspectSystemdNetworkdAndNetplan(t *testing.T) {
	root := t.TempDir()
	d := testDetector(t, root)

	mustMkdir(t, filepath.Join(root, "run", "systemd", "netif", "links"))
	mustWrite(t, filepath.Join(root, "run", "systemd", "netif", "links", "2"), "ADMIN_STATE=configured\nNETWORK_FILE=/run/systemd/network/10-netplan-eth0.network\n")
	mustWrite(t, filepath.Join(root, "sys", "class", "net", "eth0", "ifindex"), "2\n")
	mustMkdir(t, filepath.Join(root, "etc", "netplan"))
	mustWrite(t, filepath.Join(root, "etc", "netplan", "00-installer-config.yaml"), "network:\n  version: 2\n  renderer: networkd\n")
	mustMkdir(t, filepath.Join(root, "run", "systemd", "network"))
	mustWrite(t, filepath.Join(root, "run", "systemd", "network", "10-netplan-eth0.network"), "[Match]\nName=eth0\n")

	snap := d.Inspect([]string{"eth0", "usb0"})
	if !snap.SystemdNetworkd {
		t.Fatal("expected systemd-networkd detection from /run/systemd/netif/links")
	}
	if !snap.Netplan || snap.NetplanRenderer != RendererNetworkd {
		t.Fatalf("netplan=%v renderer=%s", snap.Netplan, snap.NetplanRenderer)
	}
	if got := snap.DetectedManagers; len(got) != 2 || got[0] != ManagerSystemdNetworkd || got[1] != ManagerNetplan {
		t.Fatalf("detected_managers=%v", got)
	}
	if snap.Owner("eth0") != ManagerSystemdNetworkd {
		t.Fatalf("eth0 owner=%s", snap.Owner("eth0"))
	}
	if snap.Owner("usb0") != ManagerNone {
		t.Fatalf("usb0 owner=%s", snap.Owner("usb0"))
	}
	if !snap.AnyRuntime() || !snap.Managed("eth0") || snap.Managed("usb0") {
		t.Fatalf("managed flags eth0=%v usb0=%v", snap.Managed("eth0"), snap.Managed("usb0"))
	}
}

func TestInspectNetplanRendererNetworkManager(t *testing.T) {
	root := t.TempDir()
	d := testDetector(t, root)
	mustMkdir(t, filepath.Join(root, "run", "NetworkManager"))
	mustMkdir(t, filepath.Join(root, "etc", "netplan"))
	mustWrite(t, filepath.Join(root, "etc", "netplan", "01-network-manager-all.yaml"), "network:\n  renderer: NetworkManager\n")
	mustWrite(t, filepath.Join(root, "sys", "class", "net", "eth0", "ifindex"), "3\n")
	mustMkdir(t, filepath.Join(root, "run", "NetworkManager", "devices"))
	mustWrite(t, filepath.Join(root, "run", "NetworkManager", "devices", "3"), "ifindex=3\n")

	snap := d.Inspect([]string{"eth0"})
	if !snap.NetworkManager || !snap.Netplan {
		t.Fatalf("nm=%v netplan=%v", snap.NetworkManager, snap.Netplan)
	}
	if snap.NetplanRenderer != RendererNetworkManager {
		t.Fatalf("renderer=%s", snap.NetplanRenderer)
	}
	if snap.Owner("eth0") != ManagerNetworkManager {
		t.Fatalf("owner=%s", snap.Owner("eth0"))
	}
}

func TestInspectDHCPCDFromPIDAndProc(t *testing.T) {
	root := t.TempDir()
	d := testDetector(t, root)
	mustMkdir(t, filepath.Join(root, "proc", "77"))
	mustWrite(t, filepath.Join(root, "proc", "77", "comm"), "dhcpcd\n")
	mustMkdir(t, filepath.Join(root, "run", "dhcpcd"))
	mustWrite(t, filepath.Join(root, "run", "dhcpcd", "eth0.pid"), "77\n")
	mustWrite(t, filepath.Join(root, "sys", "class", "net", "eth0", "ifindex"), "2\n")
	mustWrite(t, filepath.Join(root, "sys", "class", "net", "usb0", "ifindex"), "5\n")

	snap := d.Inspect([]string{"eth0", "usb0"})
	if !snap.DHCPCD {
		t.Fatal("expected dhcpcd detection")
	}
	if snap.Owner("eth0") != ManagerDHCPCD {
		t.Fatalf("eth0 owner=%s", snap.Owner("eth0"))
	}
	if snap.Owner("usb0") != ManagerDHCPCD {
		t.Fatalf("global dhcpcd should own unmanaged usb0, got %s", snap.Owner("usb0"))
	}
}

func TestInspectDHCPCDWithNetworkdUnmanaged(t *testing.T) {
	root := t.TempDir()
	d := testDetector(t, root)
	d.Run = func(name string, args ...string) (string, error) {
		if name == "systemctl" && len(args) == 2 && args[0] == "is-active" {
			if args[1] == "dhcpcd" || args[1] == "systemd-networkd" {
				return "active\n", nil
			}
		}
		return "", os.ErrNotExist
	}
	mustWrite(t, filepath.Join(root, "run", "systemd", "netif", "links", "5"), "ADMIN_STATE=unmanaged\n")
	mustWrite(t, filepath.Join(root, "sys", "class", "net", "usb0", "ifindex"), "5\n")

	snap := d.Inspect([]string{"usb0"})
	if !snap.DHCPCD || !snap.SystemdNetworkd {
		t.Fatalf("dhcpcd=%v networkd=%v", snap.DHCPCD, snap.SystemdNetworkd)
	}
	if snap.Owner("usb0") != ManagerDHCPCD {
		t.Fatalf("unmanaged usb0 should be owned by dhcpcd, got %s", snap.Owner("usb0"))
	}
}

func TestInspectDHCPCDFromSystemctlAndPgrep(t *testing.T) {
	root := t.TempDir()
	d := testDetector(t, root)
	d.Run = func(name string, args ...string) (string, error) {
		if name == "systemctl" && len(args) == 2 && args[0] == "is-active" && args[1] == "dhcpcd" {
			return "active\n", nil
		}
		if name == "pgrep" {
			return "88\n", nil
		}
		return "", os.ErrNotExist
	}
	snap := d.Inspect(nil)
	if !snap.DHCPCD {
		t.Fatal("expected dhcpcd from systemctl/pgrep hooks")
	}
}

func TestInspectNetworkdFromSystemctl(t *testing.T) {
	root := t.TempDir()
	d := testDetector(t, root)
	d.Run = func(name string, args ...string) (string, error) {
		if name == "systemctl" && len(args) == 2 && args[1] == "systemd-networkd" {
			return "active\n", nil
		}
		return "inactive\n", os.ErrInvalid
	}
	snap := d.Inspect(nil)
	if !snap.SystemdNetworkd {
		t.Fatal("expected systemd-networkd from systemctl is-active")
	}
}

func TestInspectUnmanagedNetworkdLink(t *testing.T) {
	root := t.TempDir()
	d := testDetector(t, root)
	mustMkdir(t, filepath.Join(root, "run", "systemd", "netif", "links"))
	mustWrite(t, filepath.Join(root, "run", "systemd", "netif", "links", "4"), "ADMIN_STATE=unmanaged\n")
	mustWrite(t, filepath.Join(root, "sys", "class", "net", "usb0", "ifindex"), "4\n")
	snap := d.Inspect([]string{"usb0"})
	if snap.Owner("usb0") != ManagerNone {
		t.Fatalf("unmanaged link owner=%s", snap.Owner("usb0"))
	}
}

func TestHarmonyActiveStillFollowsDetection(t *testing.T) {
	if !HarmonyActive("auto", true) || HarmonyActive("auto", false) {
		t.Fatal("auto should follow detection")
	}
	if !HarmonyActive("enabled", false) || HarmonyActive("disabled", true) {
		t.Fatal("enabled/disabled semantics changed")
	}
}

func testDetector(t *testing.T, root string) Detector {
	t.Helper()
	mustMkdir(t, filepath.Join(root, "proc"))
	return Detector{
		Paths:    []string{filepath.Join(root, "run", "NetworkManager")},
		ProcRoot: filepath.Join(root, "proc"),
		SysRoot:  filepath.Join(root, "sys"),
		RunRoot:  filepath.Join(root, "run"),
		EtcRoot:  filepath.Join(root, "etc"),
		VarRoot:  filepath.Join(root, "var"),
	}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
