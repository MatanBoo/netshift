package tether

import (
	"os"
	"path/filepath"
	"testing"
)

func writeIface(t *testing.T, root, name, driver, operstate string) {
	t.Helper()
	dir := filepath.Join(root, "class", "net", name)
	if err := os.MkdirAll(filepath.Join(dir, "device"), 0o755); err != nil {
		t.Fatal(err)
	}
	if operstate != "" {
		if err := os.WriteFile(filepath.Join(dir, "operstate"), []byte(operstate+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if driver == "" {
		return
	}
	driverDir := filepath.Join(root, "bus", "usb", "drivers", driver)
	if err := os.MkdirAll(driverDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(driverDir, filepath.Join(dir, "device", "driver")); err != nil {
		t.Fatal(err)
	}
}

func TestDetectUSBTetherFromMockSysfs(t *testing.T) {
	root := t.TempDir()
	writeIface(t, root, "lo", "", "unknown")
	writeIface(t, root, "eth0", "e1000e", "up")
	writeIface(t, root, "docker0", "", "up")
	writeIface(t, root, "tailscale0", "", "unknown")
	writeIface(t, root, "br-abc", "", "up")
	writeIface(t, root, "veth123", "", "up")
	writeIface(t, root, "wlan0", "iwlwifi", "up")
	writeIface(t, root, "enxda0c7573d807", "rndis_host", "down")
	writeIface(t, root, "usb0", "cdc_ether", "up")

	d := Detector{SysRoot: root}
	if got := d.Driver("enxda0c7573d807"); got != "rndis_host" {
		t.Fatalf("driver=%q", got)
	}
	if d.IsTether("eth0", "eth0") {
		t.Fatal("primary ethernet must never be treated as USB tether")
	}
	if d.IsTether("docker0", "eth0") || d.IsTether("tailscale0", "eth0") || d.IsTether("veth123", "eth0") {
		t.Fatal("virtual interfaces must be skipped")
	}
	if !d.IsTether("enxda0c7573d807", "eth0") || !d.IsTether("usb0", "eth0") {
		t.Fatal("expected USB tethering drivers to match")
	}

	got := d.Detect("eth0")
	if got != "usb0" {
		t.Fatalf("Detect prefer UP tether, got %q", got)
	}
	list := d.List("eth0")
	if len(list) != 2 || list[0] != "usb0" || list[1] != "enxda0c7573d807" {
		t.Fatalf("list=%v", list)
	}
}

func TestDetectIgnoresPrimaryEvenWithUSBDriver(t *testing.T) {
	root := t.TempDir()
	writeIface(t, root, "eth0", "rndis_host", "up")
	writeIface(t, root, "enxabc", "cdc_ncm", "up")
	d := Detector{SysRoot: root}
	if d.Detect("eth0") != "enxabc" {
		t.Fatalf("primary must be excluded, got %q", d.Detect("eth0"))
	}
}

func TestResolveBackup(t *testing.T) {
	if got := ResolveBackup("auto", "eth0", true, false, false, "enx1"); got != "enx1" {
		t.Fatalf("auto detect: %s", got)
	}
	if got := ResolveBackup("usb0", "eth0", true, false, false, "enx1"); got != "enx1" {
		t.Fatalf("missing usb0 should detect: %s", got)
	}
	if got := ResolveBackup("usb0", "eth0", true, true, false, "enx1"); got != "enx1" {
		t.Fatalf("down usb0 should detect: %s", got)
	}
	if got := ResolveBackup("usb0", "eth0", true, true, true, "enx1"); got != "usb0" {
		t.Fatalf("up usb0 should stay: %s", got)
	}
	if got := ResolveBackup("usb0", "eth0", false, false, false, "enx1"); got != "usb0" {
		t.Fatalf("detect disabled: %s", got)
	}
	if got := ResolveBackup("usb0", "eth0", true, false, false, "eth0"); got != "usb0" {
		t.Fatalf("must not select primary: %s", got)
	}
}

func TestSkipName(t *testing.T) {
	skipped := []string{"lo", "eth0", "tailscale0", "docker0", "br-lan", "veth0", "auto"}
	for _, name := range skipped {
		if !SkipName(name, "eth0") {
			t.Errorf("expected skip %s", name)
		}
	}
	if SkipName("enxda0c7573d807", "eth0") || SkipName("usb0", "eth0") {
		t.Fatal("usb tether names should be eligible")
	}
}
