package daemon

import (
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/dhcp"
	"github.com/MatanBoo/netshift/internal/netmgr"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
)

func TestSetProfileLiveAndPersist(t *testing.T) {
	d, routes := harmonyDaemon(t)
	saverBefore := d.Status().CellularSaver
	if err := d.SetProfile("gaming"); err != nil {
		t.Fatal(err)
	}
	st := d.Status()
	if st.Profile.Current != "gaming" {
		t.Fatalf("profile=%s", st.Profile.Current)
	}
	if st.Thresholds.LatencyThresholdMs != 80 || st.Thresholds.PacketLossThreshold != 2 || st.Thresholds.ProbeInterval != "1s" {
		t.Fatalf("thresholds=%+v", st.Thresholds)
	}
	if st.Thresholds.Cooldown != "8s" || st.Thresholds.RecoveryWindow != "45s" {
		t.Fatalf("hysteresis=%+v", st.Thresholds)
	}
	if st.CellularSaver.Enabled != saverBefore.Enabled || st.CellularSaver.IntervalSeconds != saverBefore.IntervalSeconds {
		t.Fatalf("cellular saver changed: %+v", st.CellularSaver)
	}

	loss := 12.0
	if err := d.UpdateThresholds(api.ThresholdsRequest{PacketLossThreshold: &loss}); err != nil {
		t.Fatal(err)
	}
	if d.Status().Profile.Current != "custom" {
		t.Fatalf("expected custom, got %s", d.Status().Profile.Current)
	}

	restarted := New(testConfigWithState(d.cfg.StateFile), slog.New(slog.NewTextHandler(io.Discard, nil)), &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, routes)
	if err := restarted.LoadRuntimeState(); err != nil {
		t.Fatal(err)
	}
	if restarted.Status().Profile.Current != "custom" || restarted.Status().Thresholds.PacketLossThreshold != 12 {
		t.Fatalf("persist=%+v", restarted.Status().Profile)
	}
}

func TestSetTrustUSBTetherLiveAndPersist(t *testing.T) {
	d, routes := harmonyDaemon(t)
	if d.TrustUSBTether() || d.Status().TrustUSBTether {
		t.Fatal("USB trust must default off")
	}
	if err := d.SetTrustUSBTether(true); err != nil {
		t.Fatal(err)
	}
	if !d.TrustUSBTether() || !d.Status().TrustUSBTether {
		t.Fatal("USB trust should be on")
	}
	restarted := New(testConfigWithState(d.cfg.StateFile), slog.New(slog.NewTextHandler(io.Discard, nil)), &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, routes)
	if err := restarted.LoadRuntimeState(); err != nil {
		t.Fatal(err)
	}
	if !restarted.TrustUSBTether() {
		t.Fatal("USB trust should survive restart")
	}
}

func TestSetWebLanguageLiveAndPersist(t *testing.T) {
	d, routes := harmonyDaemon(t)
	if err := d.SetWebLanguage("ru"); err != nil {
		t.Fatal(err)
	}
	if d.WebLanguage() != "ru" || d.Status().WebLanguage != "ru" {
		t.Fatalf("language=%q status=%q", d.WebLanguage(), d.Status().WebLanguage)
	}
	if err := d.SetWebLanguage("auto"); err != nil {
		t.Fatal(err)
	}
	if d.WebLanguage() != "" {
		t.Fatalf("auto language=%q", d.WebLanguage())
	}
	if err := d.SetWebLanguage("he"); err != nil {
		t.Fatal(err)
	}
	restarted := New(testConfigWithState(d.cfg.StateFile), slog.New(slog.NewTextHandler(io.Discard, nil)), &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, routes)
	if err := restarted.LoadRuntimeState(); err != nil {
		t.Fatal(err)
	}
	if restarted.WebLanguage() != "he" {
		t.Fatalf("persist language=%q", restarted.WebLanguage())
	}
	if err := d.SetWebLanguage("klingon"); err == nil {
		t.Fatal("expected invalid language error")
	}
}

func TestNetworkManagerModeAndDriftReconcile(t *testing.T) {
	d, mem := harmonyDaemon(t)
	fixed := time.Date(2026, 12, 24, 15, 4, 5, 0, time.UTC)
	d.SetClock(func() time.Time { return fixed })
	d.SetNMDetect(func() bool { return true })

	if err := d.SetNetworkManagerMode("enabled"); err != nil {
		t.Fatal(err)
	}
	st := d.Status()
	if !st.NetworkManager.Detected || st.NetworkManager.Mode != "enabled" || !st.NetworkManager.Active {
		t.Fatalf("nm=%+v", st.NetworkManager)
	}

	if err := mem.Reconcile(
		route.Spec{Iface: "eth0", Metric: 100},
		route.Spec{Iface: "usb0", Metric: 500},
	); err != nil {
		t.Fatal(err)
	}
	mem.Live = []route.Observed{{Iface: "eth0", Metric: 20100}, {Iface: "usb0", Metric: 500}}
	d.mu.Lock()
	d.primary.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.1.1")}
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.42.1")}
	d.mu.Unlock()

	d.reconcileNMDrift(fixed)
	got := d.Status().NetworkManager
	if got.Reconciliations != 1 {
		t.Fatalf("reconciliations=%d calls=%d live=%v", got.Reconciliations, mem.Calls, mem.Live)
	}
	if got.LastReconcileAt == nil || !got.LastReconcileAt.Equal(fixed) {
		t.Fatalf("last_reconcile_at=%v", got.LastReconcileAt)
	}

	d.reconcileNMDrift(fixed)
	if d.Status().NetworkManager.Reconciliations != 1 {
		t.Fatal("second pass should not count a no-op reconcile")
	}

	if err := d.SetNetworkManagerMode("disabled"); err != nil {
		t.Fatal(err)
	}
	mem.Live = []route.Observed{{Iface: "eth0", Metric: 9}, {Iface: "usb0", Metric: 9}}
	d.reconcileNMDrift(fixed)
	if d.Status().NetworkManager.Reconciliations != 1 {
		t.Fatal("disabled harmony must not reconcile")
	}
}

func TestNetworkManagerDriftRestoresECMP(t *testing.T) {
	d, mem := harmonyDaemon(t)
	d.SetNMDetect(func() bool { return true })
	if err := d.SetNetworkManagerMode("enabled"); err != nil {
		t.Fatal(err)
	}
	mode := "on"
	allow := true
	if err := d.UpdateLoadBalance(api.LoadBalanceRequest{Mode: &mode, AllowMetered: &allow}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC)
	d.SetClock(func() time.Time { return now })
	d.mu.Lock()
	d.primary.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.1.1")}
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.42.1")}
	addHealthy(d, now)
	d.mu.Unlock()
	d.evaluate(now.Add(6 * time.Second))
	if len(mem.Multipath) < 2 {
		t.Fatalf("expected ECMP before drift: %+v", mem.Multipath)
	}

	// NetworkManager replaced the multipath default with unicast routes at the
	// same metrics. Metric-only drift checks miss this.
	mem.Multipath = nil
	mem.MultipathMetric = 0
	mem.Live = []route.Observed{{Iface: "eth0", Metric: 100}, {Iface: "usb0", Metric: 100}}
	d.reconcileNMDrift(now.Add(7 * time.Second))
	if len(mem.Multipath) < 2 {
		t.Fatalf("NM drift must restore ECMP, hops=%+v live=%v", mem.Multipath, mem.Live)
	}
	if d.Status().NetworkManager.Reconciliations != 1 {
		t.Fatalf("reconciliations=%d", d.Status().NetworkManager.Reconciliations)
	}
}

func TestSystemdNetworkdDriftReconcileAfterDHCPRenewal(t *testing.T) {
	d, mem := harmonyDaemon(t)
	fixed := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	d.SetClock(func() time.Time { return fixed })
	d.SetNetmgrDetect(func() netmgr.Snapshot {
		return netmgr.Snapshot{
			SystemdNetworkd:  true,
			Netplan:          true,
			NetplanRenderer:  netmgr.RendererNetworkd,
			DetectedManagers: []string{netmgr.ManagerSystemdNetworkd, netmgr.ManagerNetplan},
			Interfaces: []netmgr.InterfaceOwner{
				{Name: "eth0", Manager: netmgr.ManagerSystemdNetworkd},
				{Name: "usb0", Manager: netmgr.ManagerNone},
			},
		}
	})
	st := d.Status()
	if st.NetworkManager.Detected {
		t.Fatal("NetworkManager detected flag must stay false for backward compatibility")
	}
	if !st.NetworkManager.Active || st.NetworkManager.Mode != "auto" {
		t.Fatalf("nm=%+v", st.NetworkManager)
	}
	if len(st.NetworkManager.DetectedManagers) != 2 || st.NetworkManager.DetectedManagers[0] != "systemd-networkd" {
		t.Fatalf("detected_managers=%v", st.NetworkManager.DetectedManagers)
	}

	if err := mem.Reconcile(
		route.Spec{Iface: "eth0", Metric: 100},
		route.Spec{Iface: "usb0", Metric: 500},
	); err != nil {
		t.Fatal(err)
	}
	// systemd-networkd DHCP renewal rewrote the primary default-route metric.
	mem.Live = []route.Observed{{Iface: "eth0", Metric: 1024}, {Iface: "usb0", Metric: 500}}
	d.mu.Lock()
	d.primary.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.1.1")}
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.42.1")}
	d.mu.Unlock()
	d.reconcileNMDrift(fixed)
	if d.Status().NetworkManager.Reconciliations != 1 {
		t.Fatalf("reconciliations=%d live=%v", d.Status().NetworkManager.Reconciliations, mem.Live)
	}
}

func TestDHCPCDSkipAutoDHCPOnManagedBackup(t *testing.T) {
	d, _ := harmonyDaemon(t)
	d.SetNetmgrDetect(func() netmgr.Snapshot {
		return netmgr.Snapshot{
			DHCPCD:           true,
			DetectedManagers: []string{netmgr.ManagerDHCPCD},
			Interfaces: []netmgr.InterfaceOwner{
				{Name: "eth0", Manager: netmgr.ManagerDHCPCD},
				{Name: "usb0", Manager: netmgr.ManagerDHCPCD},
			},
		}
	})
	admin := &skipAdmin{view: dhcp.LinkView{Name: "usb0", Exists: true, Up: false}}
	m := &dhcp.Maintainer{Admin: admin, Dialer: skipDialer{}}
	d.SetMaintainer(m)
	d.maintainBackup()
	time.Sleep(40 * time.Millisecond)
	m.Stop()
	if admin.bringUps != 0 || admin.applies != 0 {
		t.Fatalf("dhcpcd-managed backup was disturbed: bringUps=%d applies=%d", admin.bringUps, admin.applies)
	}
	st := d.Status()
	if !st.NetworkManager.Active {
		t.Fatal("auto mode should enable harmony when dhcpcd is detected")
	}
	if st.NetworkManager.Detected {
		t.Fatal("detected should remain NetworkManager-specific")
	}
}

func TestNetworkManagerConfigBackwardCompatible(t *testing.T) {
	d, _ := harmonyDaemon(t)
	d.SetNMDetect(func() bool { return true })
	st := d.Status()
	if !st.NetworkManager.Detected || !st.NetworkManager.Active || st.NetworkManager.Mode != "auto" {
		t.Fatalf("legacy NM auto status=%+v", st.NetworkManager)
	}
	if err := d.SetNetworkManagerMode("disabled"); err != nil {
		t.Fatal(err)
	}
	if d.Status().NetworkManager.Active {
		t.Fatal("disabled mode must turn harmony off")
	}
}

type skipAdmin struct {
	view     dhcp.LinkView
	bringUps int
	applies  int
}

func (s *skipAdmin) Inspect(string) (dhcp.LinkView, error) { return s.view, nil }
func (s *skipAdmin) BringUp(string) error {
	s.bringUps++
	s.view.Up = true
	return nil
}
func (s *skipAdmin) HardwareAddr(string) ([]byte, error) {
	return []byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x01}, nil
}
func (s *skipAdmin) ApplyLease(string, string, dhcp.Lease, int) error {
	s.applies++
	return nil
}

type skipDialer struct{}

func (skipDialer) Dial(string) (dhcp.Transport, error) { return nil, nil }

func TestLegacyConfigStatusDefaults(t *testing.T) {
	d, _ := harmonyDaemon(t)
	st := d.Status()
	if st.Profile.Current != "balanced" {
		t.Fatalf("profile=%s", st.Profile.Current)
	}
	if st.NetworkManager.Mode != "auto" {
		t.Fatalf("mode=%s", st.NetworkManager.Mode)
	}
	if len(st.Profile.Presets) != 3 {
		t.Fatalf("presets=%d", len(st.Profile.Presets))
	}
}

func harmonyDaemon(t *testing.T) (*Daemon, *route.Memory) {
	t.Helper()
	cfg := config.Defaults()
	cfg.Conntrack.Mode = "off"
	cfg.IPv6.Mode = "off"
	cfg.Interfaces.Primary.Name = "eth0"
	cfg.Interfaces.Backup.Name = "usb0"
	cfg.NormalizeInterfaces()
	cfg.StateFile = t.TempDir() + "/state.json"
	cfg.History.Path = t.TempDir() + "/history.jsonl"
	cfg.Web.Enabled = false
	cfg.API.Socket = ""
	cfg.Profile = config.ProfileBalanced
	cfg.NetworkManager = config.NetworkManagerAuto
	mem := &route.Memory{}
	route.ResetGatewayCache()
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, mem)
	d.SetNMDetect(func() bool { return false })
	isolateVPN(d)
	return d, mem
}

func TestHarmonyDaemonDoesNotWriteStateUntilChange(t *testing.T) {
	d, _ := harmonyDaemon(t)
	if _, err := os.Stat(d.cfg.StateFile); err == nil {
		t.Fatal("startup should not write state.json")
	}
}
