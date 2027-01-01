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
	if len(list) != 1 || list[0] != "usb0" {
		t.Fatalf("list=%v", list)
	}
	if err := os.WriteFile(filepath.Join(root, "class", "net", "enxda0c7573d807", "carrier"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	list = d.List("eth0")
	if len(list) != 2 || list[0] != "usb0" || list[1] != "enxda0c7573d807" {
		t.Fatalf("carrier-up admin-down tether missing: %v", list)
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

func TestDetectBluetoothPAN(t *testing.T) {
	root := t.TempDir()
	writeIface(t, root, "wlan0", "iwlwifi", "up")
	writeIface(t, root, "bnep0", "bnep", "up")
	d := Detector{SysRoot: root}
	if !d.IsTether("bnep0", "wlan0") {
		t.Fatal("Bluetooth PAN should count as a tether")
	}
	if got := d.Detect("wlan0"); got != "bnep0" {
		t.Fatalf("Detect bluetooth: %q", got)
	}
}

func TestDetectPrimaryPrefersDefaultRouteWifi(t *testing.T) {
	root := t.TempDir()
	writeIface(t, root, "wlan0", "iwlwifi", "up")
	writeIface(t, root, "enp1s0", "e1000e", "down")
	writeIface(t, root, "usb0", "cdc_ether", "up")
	route := filepath.Join(t.TempDir(), "route")
	body := "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT\n" +
		"wlan0\t00000000\t0101A8C0\t0003\t0\t0\t600\t00000000\t0\t0\t0\n" +
		"usb0\t00000000\t81A8C0\t0003\t0\t0\t700\t00000000\t0\t0\t0\n"
	if err := os.WriteFile(route, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	d := Detector{SysRoot: root, RoutePath: route}
	if got := d.DetectPrimary(); got != "wlan0" {
		t.Fatalf("primary=%q", got)
	}
	if got := d.DetectStandby("wlan0"); got != "usb0" {
		t.Fatalf("backup=%q", got)
	}
}

func TestDetectPrimaryFollowsEthernetWhenItBecomesDefault(t *testing.T) {
	root := t.TempDir()
	writeIface(t, root, "wlan0", "iwlwifi", "up")
	writeIface(t, root, "enp1s0", "e1000e", "up")
	route := filepath.Join(t.TempDir(), "route")
	body := "Iface Destination Gateway Flags RefCnt Use Metric Mask MTU Window IRTT\n" +
		"enp1s0 00000000 0101A8C0 0003 0 0 100 00000000 0 0 0\n" +
		"wlan0 00000000 0101A8C0 0003 0 0 600 00000000 0 0 0\n"
	if err := os.WriteFile(route, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	d := Detector{SysRoot: root, RoutePath: route}
	if got := d.DetectPrimary(); got != "enp1s0" {
		t.Fatalf("primary=%q", got)
	}
	if got := d.DetectStandby("enp1s0"); got != "wlan0" {
		t.Fatalf("backup=%q", got)
	}
}

func TestDetectPrimaryKeepsWifiWhenOnlyTetherHasDefaultRoute(t *testing.T) {
	root := t.TempDir()
	writeIface(t, root, "wlan0", "iwlwifi", "down")
	writeIface(t, root, "usb0", "cdc_ether", "up")
	route := filepath.Join(t.TempDir(), "route")
	body := "Iface Destination Gateway Flags RefCnt Use Metric Mask MTU Window IRTT\n" +
		"usb0 00000000 81A8C0 0003 0 0 100 00000000 0 0 0\n"
	if err := os.WriteFile(route, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	d := Detector{SysRoot: root, RoutePath: route}
	if got := d.DetectPrimary(); got != "wlan0" {
		t.Fatalf("primary=%q", got)
	}
}

func TestDetectStandbySecondAdapter(t *testing.T) {
	root := t.TempDir()
	writeIface(t, root, "wlan0", "iwlwifi", "up")
	writeIface(t, root, "enp1s0", "e1000e", "up")
	d := Detector{SysRoot: root}
	if got := d.Detect("wlan0"); got != "" {
		t.Fatalf("USB detect should ignore ethernet, got %q", got)
	}
	if got := d.DetectStandby("wlan0"); got != "enp1s0" {
		t.Fatalf("standby adapter: %q", got)
	}
}

func TestDetectStandbyIgnoresCableLessAdapter(t *testing.T) {
	root := t.TempDir()
	writeIface(t, root, "wlan0", "iwlwifi", "up")
	writeIface(t, root, "enp1s0", "e1000e", "down")
	d := Detector{SysRoot: root}
	if got := d.DetectStandby("wlan0"); got != "" {
		t.Fatalf("cable-less ethernet must not be a backup, got %q", got)
	}
}

func TestHasDefaultRoute(t *testing.T) {
	route := filepath.Join(t.TempDir(), "route")
	body := "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT\n" +
		"wlan0\t00000000\t0101A8C0\t0003\t0\t0\t600\t00000000\t0\t0\t0\n"
	if err := os.WriteFile(route, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	d := Detector{RoutePath: route}
	if !d.HasDefaultRoute("wlan0") {
		t.Fatal("wlan0 should have a default route")
	}
	if d.HasDefaultRoute("usb0") {
		t.Fatal("usb0 should not have a default route")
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
