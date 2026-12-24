package daemon

import (
	"context"
	"io"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"os"
	"path/filepath"

	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/dhcp"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
	"github.com/MatanBoo/netshift/internal/tether"
)

type fakeChecker struct {
	mu    sync.Mutex
	links map[string]probe.LinkStatus
}

func (f *fakeChecker) Inspect(iface, configuredGateway string) (probe.LinkStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.links[iface]
	st.Name = iface
	return st, nil
}

func (f *fakeChecker) set(iface string, st probe.LinkStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.links[iface] = st
}

type fakeProber struct {
	mu      sync.Mutex
	success map[string]bool
	latency time.Duration
}

func (f *fakeProber) Probe(ctx context.Context, iface string, src net.IP, target string, timeout time.Duration) probe.TargetResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	ok := f.success[iface]
	return probe.TargetResult{Target: target, Success: ok, Latency: f.latency}
}

func testConfig() config.Config {
	cfg := config.Defaults()
	cfg.Interfaces.Primary.Name = "eth0"
	cfg.Interfaces.Backup.Name = "usb0"
	cfg.Probes.Interval = config.Duration(20 * time.Millisecond)
	cfg.Probes.Timeout = config.Duration(10 * time.Millisecond)
	cfg.Probes.Window = config.Duration(200 * time.Millisecond)
	cfg.Failover.MinSamples = 3
	cfg.Failover.Cooldown = config.Duration(50 * time.Millisecond)
	cfg.Failover.RecoveryWindow = config.Duration(80 * time.Millisecond)
	cfg.Routing.ReconcileEvery = config.Duration(20 * time.Millisecond)
	cfg.API.Socket = ""
	cfg.History.Path = ""
	cfg.History.Size = 20
	cfg.AutoDHCP = false
	cfg.AutoDetectUSB = false
	return cfg
}

func upLink(ip, gw string) probe.LinkStatus {
	return probe.LinkStatus{
		Exists:  true,
		LinkUp:  true,
		Address: net.ParseIP(ip),
		Gateway: net.ParseIP(gw),
		HasIP:   true,
		HasGW:   true,
	}
}

func TestDaemonFailoverAndManualOverride(t *testing.T) {
	cfg := testConfig()
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}
	prober := &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 20 * time.Millisecond}
	routes := &route.Memory{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := New(cfg, log, checker, prober, routes)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Drive probe + evaluate without starting the API listener.
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		d.probeOnce(ctx, d.primary, cfg.Probes.Timeout.Duration())
		d.probeOnce(ctx, d.backup, cfg.Probes.Timeout.Duration())
		d.evaluate(time.Now())
		time.Sleep(20 * time.Millisecond)
	}
	if d.Status().Active != "eth0" {
		t.Fatalf("expected primary active, got %s", d.Status().Active)
	}

	prober.mu.Lock()
	prober.success["eth0"] = false
	prober.mu.Unlock()
	checker.set("eth0", probe.LinkStatus{Exists: true, LinkUp: false})

	deadline = time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		d.probeOnce(ctx, d.primary, cfg.Probes.Timeout.Duration())
		d.probeOnce(ctx, d.backup, cfg.Probes.Timeout.Duration())
		d.evaluate(time.Now())
		if d.engine.Active() == "usb0" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if d.Status().Active != "usb0" {
		t.Fatalf("expected failover to backup, status=%+v", d.Status())
	}
	if routes.Active.Iface != "usb0" && routes.Standby.Iface != "usb0" {
		t.Fatalf("routes not updated: %+v %+v", routes.Active, routes.Standby)
	}

	if err := d.Switch("primary"); err != nil {
		t.Fatal(err)
	}
	st := d.Status()
	if st.Mode != "manual" || st.Active != "eth0" {
		t.Fatalf("manual switch failed: %+v", st)
	}
	if err := d.Auto(); err != nil {
		t.Fatal(err)
	}
	if d.Status().Mode != "auto" {
		t.Fatal("expected auto mode")
	}

	st = d.Status()
	if len(st.Interfaces) != 2 {
		t.Fatalf("interfaces=%d", len(st.Interfaces))
	}
	if len(st.Interfaces[0].Samples) == 0 || len(st.Interfaces[1].Samples) == 0 {
		t.Fatalf("expected probe samples for charts: %+v", st.Interfaces)
	}
	if st.WebListen == "" {
		t.Fatal("expected web listen address in status")
	}
}

func TestDaemonAutoDHCPToggleAndReadOnlyPersist(t *testing.T) {
	cfg := testConfig()
	cfg.AutoDHCP = true
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}
	prober := &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 20 * time.Millisecond}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := New(cfg, log, checker, prober, &route.Memory{})
	d.SetMaintainer(&dhcp.Maintainer{})

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("auto_dhcp: true\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755); _ = os.Chmod(path, 0o644) })
	d.SetConfigPath(path)

	if err := d.SetAutoDHCP(false); err != nil {
		t.Fatal(err)
	}
	st := d.Status()
	if st.AutoDHCP {
		t.Fatal("expected auto_dhcp false in status")
	}

	if err := d.SetAutoDHCP(true); err != nil {
		t.Fatal(err)
	}
	if !d.Status().AutoDHCP {
		t.Fatal("expected auto_dhcp true in status")
	}
}

func TestDaemonDetectsUSBBackupName(t *testing.T) {
	cfg := testConfig()
	cfg.AutoDHCP = false
	cfg.AutoDetectUSB = true
	cfg.Interfaces.Backup.Name = "usb0"
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0":            upLink("192.168.1.10", "192.168.1.1"),
		"enxda0c7573d807": upLink("192.168.42.2", "192.168.42.129"),
	}}
	root := t.TempDir()
	writeSysfsIface(t, root, "eth0", "e1000e", "up")
	writeSysfsIface(t, root, "enxda0c7573d807", "rndis_host", "up")

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := New(cfg, log, checker, &fakeProber{success: map[string]bool{"eth0": true, "enxda0c7573d807": true}, latency: 15 * time.Millisecond}, &route.Memory{})
	d.SetDetector(tether.Detector{SysRoot: root})
	d.SetMaintainer(&dhcp.Maintainer{})
	d.maintainBackup()

	st := d.Status()
	if st.BackupInterface != "enxda0c7573d807" {
		t.Fatalf("backup_interface=%q", st.BackupInterface)
	}
	if st.Interfaces[1].Name != "enxda0c7573d807" {
		t.Fatalf("status backup name=%s", st.Interfaces[1].Name)
	}
}

func writeSysfsIface(t *testing.T, root, name, driver, operstate string) {
	t.Helper()
	dir := filepath.Join(root, "class", "net", name, "device")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "class", "net", name, "operstate"), []byte(operstate+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	driverDir := filepath.Join(root, "drivers", driver)
	if err := os.MkdirAll(driverDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(driverDir, filepath.Join(dir, "driver")); err != nil {
		t.Fatal(err)
	}
}
