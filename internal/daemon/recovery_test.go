package daemon

import (
	"sync"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/recovery"
	"github.com/MatanBoo/netshift/internal/route"
	"io"
	"log/slog"
)

type daemonFakeRecoveryHost struct {
	mu       sync.Mutex
	links    map[string]recovery.LinkInfo
	bounces  []string
	renewErr error
}

func (f *daemonFakeRecoveryHost) Inspect(iface string) recovery.LinkInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	info := f.links[iface]
	info.Name = iface
	return info
}
func (f *daemonFakeRecoveryHost) Bounce(iface string, pause time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bounces = append(f.bounces, iface)
	return nil
}
func (f *daemonFakeRecoveryHost) RenewDHCP(string) error { return f.renewErr }
func (f *daemonFakeRecoveryHost) ResetUSB(recovery.LinkInfo) error {
	return nil
}
func (f *daemonFakeRecoveryHost) RunHook(string, string, int, string, time.Duration) error {
	return nil
}

func TestDaemonRecoveryStatusAndToggle(t *testing.T) {
	cfg := testConfig()
	cfg.Recovery.After = config.Duration(30 * time.Second)
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.0.2.10", "192.0.2.1"),
		"usb0": upLink("192.0.2.20", "192.0.2.21"),
	}}
	prober := &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 10 * time.Millisecond}
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), checker, prober, &route.Memory{})
	isolateVPN(d)
	host := &daemonFakeRecoveryHost{links: map[string]recovery.LinkInfo{
		"eth0": {Exists: true, AdminUp: true, Carrier: true, OperUp: true},
		"usb0": {Exists: true, AdminUp: true, Carrier: true, OperUp: true, USB: true, USBAttached: true, Tethered: true},
	}}
	eng := recovery.New(host)
	eng.SetBouncePause(0)
	d.SetRecoveryEngine(eng)

	st := d.Recovery()
	if !st.Enabled {
		t.Fatal("recovery should default to enabled")
	}
	off := false
	if err := d.UpdateRecovery(api.RecoveryRequest{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if d.Recovery().Enabled {
		t.Fatal("recovery should be disabled")
	}
	on := true
	after := "45s"
	scope := "all"
	if err := d.UpdateRecovery(api.RecoveryRequest{Enabled: &on, After: &after, Scope: &scope}); err != nil {
		t.Fatal(err)
	}
	got := d.Status().Recovery
	if !got.Enabled || got.After != "45s" || got.Scope != "all" {
		t.Fatalf("status recovery=%+v", got)
	}
}

func TestDaemonManualRecoveryTrigger(t *testing.T) {
	cfg := testConfig()
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.0.2.10", "192.0.2.1"),
		"usb0": upLink("192.0.2.20", "192.0.2.21"),
	}}
	prober := &fakeProber{success: map[string]bool{"eth0": true, "usb0": false}, latency: 10 * time.Millisecond}
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), checker, prober, &route.Memory{})
	isolateVPN(d)
	host := &daemonFakeRecoveryHost{links: map[string]recovery.LinkInfo{
		"usb0": {Exists: true, AdminUp: true, Carrier: true, OperUp: true, USB: true, USBAttached: true, Tethered: true},
	}}
	eng := recovery.New(host)
	eng.SetBouncePause(0)
	d.SetRecoveryEngine(eng)

	if err := d.UpdateRecovery(api.RecoveryRequest{Trigger: "usb0"}); err != nil {
		t.Fatal(err)
	}
	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.bounces) != 1 || host.bounces[0] != "usb0" {
		t.Fatalf("bounces=%v", host.bounces)
	}
}
