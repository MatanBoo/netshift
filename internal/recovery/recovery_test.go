package recovery

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeHost struct {
	mu       sync.Mutex
	links    map[string]LinkInfo
	bounces  []string
	renews   []string
	resets   []string
	hooks    []string
	bounceFn func(string) error
	resetErr error
	hookErr  error
	renewErr error
}

func (f *fakeHost) Inspect(iface string) LinkInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.links == nil {
		return LinkInfo{Name: iface}
	}
	info := f.links[iface]
	info.Name = iface
	return info
}

func (f *fakeHost) Bounce(iface string, pause time.Duration) error {
	f.mu.Lock()
	f.bounces = append(f.bounces, iface)
	fn := f.bounceFn
	f.mu.Unlock()
	if fn != nil {
		return fn(iface)
	}
	return nil
}

func (f *fakeHost) RenewDHCP(iface string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.renews = append(f.renews, iface)
	return f.renewErr
}

func (f *fakeHost) ResetUSB(info LinkInfo) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resets = append(f.resets, info.Name)
	return f.resetErr
}

func (f *fakeHost) RunHook(command, iface string, attempt int, reason string, timeout time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hooks = append(f.hooks, iface)
	return f.hookErr
}

func usbUp() LinkInfo {
	return LinkInfo{Exists: true, AdminUp: true, Carrier: true, OperUp: true, USB: true, USBAttached: true, Tethered: true}
}

func TestSkipAdminDownUnpluggedRFKillAndManualMode(t *testing.T) {
	host := &fakeHost{links: map[string]LinkInfo{}}
	eng := New(host)
	eng.SetBouncePause(0)
	now := time.Unix(1_700_000_000, 0)

	cases := []struct {
		name string
		ob   Observation
		want string
	}{
		{
			name: "admin-down",
			ob: Observation{
				Name: "usb0",
				Link: LinkInfo{Exists: true, AdminUp: false, USB: true, USBAttached: true, Tethered: true},
			},
			want: ReasonAdminDown,
		},
		{
			name: "unplugged",
			ob: Observation{
				Name: "usb0",
				Link: LinkInfo{Exists: false, USB: true, Tethered: true},
			},
			want: ReasonAbsent,
		},
		{
			name: "usb-detached",
			ob: Observation{
				Name: "usb0",
				Link: LinkInfo{Exists: true, AdminUp: true, USB: true, USBAttached: false, Tethered: true, Carrier: true, OperUp: true},
			},
			want: ReasonUSBDetached,
		},
		{
			name: "rfkill",
			ob: Observation{
				Name: "wwan0",
				Link: LinkInfo{Exists: true, AdminUp: true, USB: true, USBAttached: true, SoftBlocked: true, Carrier: true, OperUp: true, Tethered: true},
			},
			want: ReasonRFKill,
		},
		{
			name: "nm-disconnected",
			ob: Observation{
				Name: "usb0",
				Link: LinkInfo{Exists: true, AdminUp: true, USB: true, USBAttached: true, Carrier: true, OperUp: true, Tethered: true, NMState: "disconnected"},
			},
			want: ReasonNMDisconnected,
		},
		{
			name: "nm-unmanaged",
			ob: Observation{
				Name: "usb0",
				Link: LinkInfo{Exists: true, AdminUp: true, USB: true, USBAttached: true, Carrier: true, OperUp: true, Tethered: true, NMState: "unmanaged"},
			},
			want: "",
		},
		{
			name: "tethered-no-carrier-down",
			ob: Observation{
				Name: "usb0",
				Link: LinkInfo{Exists: true, AdminUp: true, USB: true, USBAttached: true, Carrier: false, OperUp: false, Tethered: true},
			},
			want: ReasonNoCarrier,
		},
		{
			name: "tethered-no-carrier-unknown",
			ob: Observation{
				Name: "usb0",
				Link: LinkInfo{Exists: true, AdminUp: true, USB: true, USBAttached: true, Carrier: false, OperUp: true, Tethered: true},
			},
			want: "",
		},
		{
			name: "manual-mode",
			ob: Observation{
				Name:       "usb0",
				ManualMode: true,
				Pinned:     "eth0",
				Link:       usbUp(),
			},
			want: ReasonManualMode,
		},
		{
			name: "active-healthy",
			ob: Observation{
				Name:          "usb0",
				Healthy:       true,
				Active:        true,
				ActiveHealthy: true,
				Link:          usbUp(),
			},
			want: ReasonHealthy,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eng.SetSettings(DefaultSettings())
			due := eng.Tick(now, []Observation{tc.ob})
			if len(due) != 0 {
				t.Fatalf("due=%v, want none", due)
			}
			st := eng.Status([]string{tc.ob.Name}, map[string]LinkInfo{tc.ob.Name: tc.ob.Link})
			if len(st.Links) == 0 {
				t.Fatal("missing link status")
			}
			if tc.want == ReasonHealthy {
				if st.Links[0].State != StateIdle {
					t.Fatalf("state=%s", st.Links[0].State)
				}
				return
			}
			ev := eng.Recover(now, tc.ob, true)
			if tc.want == "" {
				if ev.Result != "ok" {
					t.Fatalf("recover=%+v want recovery to proceed", ev)
				}
				return
			}
			if ev.Result != "skipped" || ev.Reason != tc.want {
				t.Fatalf("recover=%+v want skip %s", ev, tc.want)
			}
		})
	}
}

func TestStallThresholdCooldownBackoffAndResetOnHealthy(t *testing.T) {
	host := &fakeHost{}
	eng := New(host)
	eng.SetBouncePause(0)
	settings := DefaultSettings()
	settings.After = 30 * time.Second
	settings.Cooldown = 120 * time.Second
	settings.MaxAttempts = 3
	eng.SetSettings(settings)

	now := time.Unix(1_700_000_000, 0)
	ob := Observation{Name: "usb0", Link: usbUp()}

	if due := eng.Tick(now, []Observation{ob}); len(due) != 0 {
		t.Fatalf("should wait for stall threshold, due=%v", due)
	}
	if due := eng.Tick(now.Add(29*time.Second), []Observation{ob}); len(due) != 0 {
		t.Fatalf("still inside threshold, due=%v", due)
	}
	due := eng.Tick(now.Add(30*time.Second), []Observation{ob})
	if len(due) != 1 || due[0] != "usb0" {
		t.Fatalf("due=%v", due)
	}
	ev := eng.Recover(now.Add(30*time.Second), ob, false)
	if ev.Result != "ok" || ev.Step != StepBounce {
		t.Fatalf("first recover=%+v", ev)
	}
	if due := eng.Tick(now.Add(40*time.Second), []Observation{ob}); len(due) != 0 {
		t.Fatalf("cooldown should block, due=%v", due)
	}

	later := now.Add(30*time.Second + 120*time.Second)
	if due := eng.Tick(later, []Observation{ob}); len(due) != 1 {
		t.Fatalf("expected second attempt, due=%v", due)
	}
	ev = eng.Recover(later, ob, false)
	if ev.Step != StepUSB {
		t.Fatalf("second step=%s", ev.Step)
	}

	healthy := ob
	healthy.Healthy = true
	eng.Tick(later.Add(time.Second), []Observation{healthy})
	st := eng.Status([]string{"usb0"}, map[string]LinkInfo{"usb0": usbUp()})
	if st.Links[0].ConsecutiveAttempts != 0 {
		t.Fatalf("healthy should reset attempts, got %d", st.Links[0].ConsecutiveAttempts)
	}
}

func TestAntiFightLatchAndInternalBounce(t *testing.T) {
	host := &fakeHost{}
	eng := New(host)
	eng.SetBouncePause(0)
	settings := DefaultSettings()
	settings.After = time.Second
	settings.IntentWindow = 60 * time.Second
	eng.SetSettings(settings)

	now := time.Unix(1_700_000_100, 0)
	ob := Observation{Name: "usb0", Link: usbUp()}
	eng.Tick(now, []Observation{ob})
	due := eng.Tick(now.Add(time.Second), []Observation{ob})
	if len(due) != 1 {
		t.Fatalf("due=%v", due)
	}

	// Internal bounce: admin-down during the bounce window must not latch.
	eng.MarkInternal("usb0", now.Add(10*time.Second))
	down := ob
	down.Link.AdminUp = false
	eng.Tick(now.Add(2*time.Second), []Observation{down})
	st := eng.Status([]string{"usb0"}, map[string]LinkInfo{"usb0": down.Link})
	if st.Links[0].Paused {
		t.Fatal("internal bounce must not trigger anti-fight latch")
	}

	ev := eng.Recover(now.Add(3*time.Second), ob, false)
	if ev.Result != "ok" {
		t.Fatalf("recover=%+v", ev)
	}

	// User brings the link down shortly after recovery.
	userDown := ob
	userDown.Link.AdminUp = false
	eng.Tick(now.Add(12*time.Second), []Observation{userDown})
	st = eng.Status([]string{"usb0"}, map[string]LinkInfo{"usb0": userDown.Link})
	if !st.Links[0].Paused || st.Links[0].Reason != ReasonManualDisconnect {
		t.Fatalf("expected manual disconnect latch, got %+v", st.Links[0])
	}

	upAgain := ob
	if due := eng.Tick(now.Add(13*time.Second), []Observation{upAgain}); len(due) != 0 {
		t.Fatalf("latched iface should not recover, due=%v", due)
	}

	healthy := upAgain
	healthy.Healthy = true
	eng.Tick(now.Add(14*time.Second), []Observation{healthy})
	st = eng.Status([]string{"usb0"}, map[string]LinkInfo{"usb0": usbUp()})
	if st.Links[0].Paused {
		t.Fatal("healthy UP link should clear the latch")
	}
}

func TestNeverBounceActiveHealthyPrimary(t *testing.T) {
	eng := New(&fakeHost{})
	now := time.Unix(1_700_000_200, 0)
	ob := Observation{
		Name:          "eth0",
		Healthy:       true,
		Active:        true,
		ActiveHealthy: true,
		Link:          LinkInfo{Exists: true, AdminUp: true, Carrier: true, OperUp: true},
	}
	settings := DefaultSettings()
	settings.Scope = ScopeAll
	settings.After = time.Second
	eng.SetSettings(settings)
	eng.Tick(now, []Observation{ob})
	if due := eng.Tick(now.Add(5*time.Second), []Observation{ob}); len(due) != 0 {
		t.Fatalf("active healthy primary recovered: %v", due)
	}
}

func TestUSBSysfsDetection(t *testing.T) {
	root := t.TempDir()
	sys := filepath.Join(root, "sys")
	dev := filepath.Join(root, "dev")
	usbDev := filepath.Join(sys, "devices", "pci0000:00", "usb1", "1-1")
	ifaceDev := filepath.Join(usbDev, "1-1:1.0", "net", "usb0")
	netDir := filepath.Join(sys, "class", "net", "usb0")
	mustMkdir(t, ifaceDev)
	mustMkdir(t, netDir)
	mustMkdir(t, filepath.Join(sys, "class", "rfkill", "rfkill0"))
	mustWrite(t, filepath.Join(usbDev, "busnum"), "1\n")
	mustWrite(t, filepath.Join(usbDev, "devnum"), "4\n")
	mustWrite(t, filepath.Join(usbDev, "idVendor"), "18d1\n")
	if err := os.Symlink(filepath.Join(sys, "bus", "usb"), filepath.Join(usbDev, "subsystem")); err != nil {
		t.Fatal(err)
	}
	mustMkdir(t, filepath.Join(sys, "bus", "usb"))
	if err := os.Symlink(ifaceDev, filepath.Join(netDir, "device")); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(netDir, "flags"), "0x1003\n")
	mustWrite(t, filepath.Join(netDir, "carrier"), "1\n")
	mustWrite(t, filepath.Join(netDir, "operstate"), "up\n")
	mustWrite(t, filepath.Join(sys, "class", "rfkill", "rfkill0", "name"), "phy0\n")
	mustWrite(t, filepath.Join(sys, "class", "rfkill", "rfkill0", "type"), "wlan\n")
	mustWrite(t, filepath.Join(sys, "class", "rfkill", "rfkill0", "soft"), "0\n")

	det := Detector{SysRoot: sys, DevRoot: dev}
	info := det.Inspect("usb0")
	if !info.Exists || !info.AdminUp || !info.USB || !info.USBAttached {
		t.Fatalf("usb inspect=%+v", info)
	}
	if !strings.HasSuffix(info.USBDevPath, filepath.Join("bus", "usb", "001", "004")) {
		t.Fatalf("usb dev path=%s", info.USBDevPath)
	}

	mustWrite(t, filepath.Join(netDir, "flags"), "0x1002\n")
	info = det.Inspect("usb0")
	if info.AdminUp {
		t.Fatal("IFF_UP clear should report admin down")
	}

	if err := os.RemoveAll(usbDev); err != nil {
		t.Fatal(err)
	}
	info = det.Inspect("usb0")
	if info.USBAttached {
		t.Fatalf("detached USB should not stay attached: %+v", info)
	}

	eth := filepath.Join(sys, "class", "net", "eth0")
	mustMkdir(t, eth)
	mustWrite(t, filepath.Join(eth, "flags"), "0x1003\n")
	mustWrite(t, filepath.Join(eth, "operstate"), "up\n")
	info = det.Inspect("eth0")
	if info.USB {
		t.Fatalf("eth0 should not look like USB: %+v", info)
	}

	wwan := filepath.Join(sys, "class", "net", "wwan0")
	mustMkdir(t, wwan)
	mustWrite(t, filepath.Join(wwan, "flags"), "0x1003\n")
	mustWrite(t, filepath.Join(sys, "class", "rfkill", "rfkill1", "name"), "wwan0\n")
	mustWrite(t, filepath.Join(sys, "class", "rfkill", "rfkill1", "type"), "wwan\n")
	mustWrite(t, filepath.Join(sys, "class", "rfkill", "rfkill1", "soft"), "1\n")
	info = det.Inspect("wwan0")
	if !info.SoftBlocked {
		t.Fatalf("wwan0 should be soft-blocked: %+v", info)
	}
}

func TestPermissionDeniedHint(t *testing.T) {
	err := errors.New("open /dev/bus/usb/001/004: permission denied")
	hint := PermissionHint(err)
	if hint == "" || !strings.Contains(strings.ToLower(hint), "usb reset") {
		t.Fatalf("hint=%q", hint)
	}
	if PermissionHint(errors.New("no such device")) != "" {
		t.Fatal("non-permission errors should not produce a privilege hint")
	}

	host := &fakeHost{resetErr: err}
	eng := New(host)
	eng.SetBouncePause(0)
	settings := DefaultSettings()
	settings.After = time.Millisecond
	eng.SetSettings(settings)
	now := time.Unix(1_700_000_300, 0)
	ob := Observation{Name: "usb0", Link: usbUp()}
	eng.Tick(now, []Observation{ob})
	eng.Recover(now.Add(time.Second), ob, false)
	ev := eng.Recover(now.Add(3*time.Minute), ob, false)
	if ev.Step != StepUSB || ev.Result != "failed" {
		t.Fatalf("usb step=%+v", ev)
	}
	if !strings.Contains(ev.Reason, "permission denied") {
		t.Fatalf("reason=%s", ev.Reason)
	}
}

func TestMaxAttemptsAndManualRecoverClearsLatch(t *testing.T) {
	host := &fakeHost{}
	eng := New(host)
	eng.SetBouncePause(0)
	settings := DefaultSettings()
	settings.After = time.Second
	settings.Cooldown = time.Second
	settings.MaxAttempts = 1
	settings.BackoffCap = 2 * time.Second
	eng.SetSettings(settings)
	now := time.Unix(1_700_000_400, 0)
	ob := Observation{Name: "usb0", Link: usbUp()}
	eng.Tick(now, []Observation{ob})
	if due := eng.Tick(now.Add(time.Second), []Observation{ob}); len(due) != 1 {
		t.Fatalf("due=%v", due)
	}
	eng.Recover(now.Add(time.Second), ob, false)
	if due := eng.Tick(now.Add(10*time.Second), []Observation{ob}); len(due) != 0 {
		t.Fatalf("max attempts should block auto recovery, due=%v", due)
	}

	eng.mu.Lock()
	eng.stateLocked("usb0").paused = true
	eng.stateLocked("usb0").pauseReason = ReasonManualDisconnect
	eng.mu.Unlock()
	ev := eng.Recover(now.Add(11*time.Second), ob, true)
	if ev.Result != "ok" || !ev.Manual {
		t.Fatalf("manual recover=%+v", ev)
	}
}

func TestDisabledEngineDoesNotQueue(t *testing.T) {
	eng := New(&fakeHost{})
	settings := DefaultSettings()
	settings.Enabled = false
	settings.After = time.Second
	eng.SetSettings(settings)
	now := time.Unix(1_700_000_500, 0)
	ob := Observation{Name: "usb0", Link: usbUp()}
	eng.Tick(now, []Observation{ob})
	if due := eng.Tick(now.Add(5*time.Second), []Observation{ob}); len(due) != 0 {
		t.Fatalf("disabled engine queued %v", due)
	}
}

func TestRecoverFailsWhenDHCPRenewFails(t *testing.T) {
	host := &fakeHost{renewErr: errors.New("nmcli renew failed")}
	eng := New(host)
	eng.SetBouncePause(0)
	ob := Observation{Name: "usb0", Link: usbUp()}
	ev := eng.Recover(time.Unix(1_700_000_000, 0), ob, true)
	if ev.Result != "failed" || !strings.Contains(ev.Reason, "dhcp renew") {
		t.Fatalf("recover=%+v", ev)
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
