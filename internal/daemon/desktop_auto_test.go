package daemon

import (
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
	"github.com/MatanBoo/netshift/internal/tether"
)

func TestMaintainPrimaryFollowsLaptopDefaultRoute(t *testing.T) {
	root := t.TempDir()
	writeSysfsIface(t, root, "wlan0", "iwlwifi", "up")
	writeSysfsIface(t, root, "usb0", "cdc_ether", "up")
	routePath := filepath.Join(t.TempDir(), "route")
	writeRoute(t, routePath, "wlan0", 600)

	cfg := testConfig()
	cfg.Interfaces.Primary.Name = "auto"
	cfg.Interfaces.Backup.Name = "auto"
	cfg.NormalizeInterfaces()
	d := New(cfg, slog.New(slog.NewTextHandler(os.Stderr, nil)), &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, &route.Memory{})
	isolateVPN(d)
	d.SetDetector(tether.Detector{SysRoot: root, RoutePath: routePath})

	d.maintainPrimary()
	d.maintainBackup()
	if d.primary.cfg.Name != "wlan0" {
		t.Fatalf("primary=%s", d.primary.cfg.Name)
	}
	if d.backup.cfg.Name != "usb0" {
		t.Fatalf("backup=%s", d.backup.cfg.Name)
	}
	if !d.cfg.PrimaryIsAuto() || !d.cfg.BackupIsAuto() {
		t.Fatal("configured auto roles must survive live resolution")
	}

	writeSysfsIface(t, root, "enp1s0", "e1000e", "up")
	writeRoute(t, routePath, "enp1s0", 100)
	d.maintainPrimary()
	d.maintainBackup()
	if d.primary.cfg.Name != "enp1s0" {
		t.Fatalf("roamed primary=%s", d.primary.cfg.Name)
	}
	if d.backup.cfg.Name != "usb0" && d.backup.cfg.Name != "wlan0" {
		t.Fatalf("roamed backup=%s", d.backup.cfg.Name)
	}
}

func TestAutoPrimaryAndBackupStayDistinct(t *testing.T) {
	cfg := testConfig()
	cfg.Interfaces.Primary.Name = "auto"
	cfg.Interfaces.Backup.Name = "auto"
	cfg.Interfaces.Chain = nil
	cfg.NormalizeInterfaces()
	d := New(cfg, slog.New(slog.NewTextHandler(os.Stderr, nil)), &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, &route.Memory{})
	isolateVPN(d)
	if d.primary == d.backup {
		t.Fatal("auto primary and auto backup must not share one runtime")
	}
	root := t.TempDir()
	writeSysfsIface(t, root, "wlan0", "iwlwifi", "up")
	routePath := filepath.Join(t.TempDir(), "route")
	writeRoute(t, routePath, "wlan0", 600)
	d.SetDetector(tether.Detector{SysRoot: root, RoutePath: routePath})
	d.maintainPrimary()
	d.maintainBackup()
	d.maintainPrimary()
	d.maintainBackup()
	if d.primary.cfg.Name != "wlan0" {
		t.Fatalf("primary=%s", d.primary.cfg.Name)
	}
	if d.backup.cfg.Name != "auto" {
		t.Fatalf("backup=%s", d.backup.cfg.Name)
	}
}

func writeRoute(t *testing.T, path, iface string, metric int) {
	t.Helper()
	body := "Iface Destination Gateway Flags RefCnt Use Metric Mask MTU Window IRTT\n" +
		iface + " 00000000 0101A8C0 0003 0 0 " + strconv.Itoa(metric) + " 00000000 0 0 0\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
