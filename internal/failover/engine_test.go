package failover

import (
	"testing"
	"time"
)

func testSettings() Settings {
	return Settings{
		PrimaryName:      "eth0",
		BackupName:       "usb0",
		MinSamples:       5,
		LossThreshold:    20,
		LatencyThreshold: 150 * time.Millisecond,
		Cooldown:         30 * time.Second,
		RecoveryWindow:   60 * time.Second,
	}
}

func healthy(name string, role Role) Snapshot {
	return Snapshot{
		Name:         name,
		Role:         role,
		LinkUp:       true,
		HasIP:        true,
		HasGateway:   true,
		Samples:      10,
		LossPct:      0,
		AvgLatency:   30 * time.Millisecond,
		P95Latency:   40 * time.Millisecond,
		LastSuccess:  true,
		Connectivity: true,
	}
}

func TestStayOnHealthyPrimary(t *testing.T) {
	e := New(testSettings())
	now := time.Unix(1000, 0)
	p := healthy("eth0", RolePrimary)
	b := healthy("usb0", RoleBackup)
	e.SelectInitial(now, p, b)
	dec := e.Evaluate(now.Add(time.Second), p, b)
	if dec.Switch {
		t.Fatalf("unexpected switch: %+v", dec)
	}
	if e.Active() != "eth0" {
		t.Fatalf("active=%s", e.Active())
	}
}

func TestFailoverOnPrimaryLinkDown(t *testing.T) {
	e := New(testSettings())
	now := time.Unix(1000, 0)
	p := healthy("eth0", RolePrimary)
	b := healthy("usb0", RoleBackup)
	e.SelectInitial(now, p, b)

	p.LinkUp = false
	p.Connectivity = false
	dec := e.Evaluate(now.Add(time.Second), p, b)
	if !dec.Switch || dec.To != "usb0" {
		t.Fatalf("expected failover to backup, got %+v", dec)
	}
}

func TestFailoverOnMissingUSBAddress(t *testing.T) {
	e := New(testSettings())
	now := time.Unix(1000, 0)
	p := healthy("eth0", RolePrimary)
	b := healthy("usb0", RoleBackup)
	e.SelectInitial(now, p, b)

	p.HasIP = false
	dec := e.Evaluate(now.Add(2*time.Second), p, b)
	if !dec.Switch || dec.To != "usb0" {
		t.Fatalf("expected failover after IP loss, got %+v", dec)
	}
}

func TestFailoverOnSustainedPacketLoss(t *testing.T) {
	e := New(testSettings())
	now := time.Unix(1000, 0)
	p := healthy("eth0", RolePrimary)
	b := healthy("usb0", RoleBackup)
	e.SelectInitial(now, p, b)

	p.LossPct = 35
	p.LastSuccess = true
	dec := e.Evaluate(now.Add(time.Second), p, b)
	if !dec.Switch || dec.To != "usb0" {
		t.Fatalf("expected failover on packet loss, got %+v", dec)
	}
}

func TestFailoverOnSustainedHighLatency(t *testing.T) {
	e := New(testSettings())
	now := time.Unix(1000, 0)
	p := healthy("eth0", RolePrimary)
	b := healthy("usb0", RoleBackup)
	e.SelectInitial(now, p, b)

	p.AvgLatency = 220 * time.Millisecond
	dec := e.Evaluate(now.Add(time.Second), p, b)
	if !dec.Switch || dec.To != "usb0" {
		t.Fatalf("expected failover on latency, got %+v", dec)
	}
}

func TestNoFailoverUntilMinSamples(t *testing.T) {
	e := New(testSettings())
	now := time.Unix(1000, 0)
	p := healthy("eth0", RolePrimary)
	b := healthy("usb0", RoleBackup)
	e.SelectInitial(now, p, b)

	p.Samples = 2
	p.LossPct = 50
	dec := e.Evaluate(now.Add(time.Second), p, b)
	if dec.Switch {
		t.Fatalf("should wait for min samples, got %+v", dec)
	}
}

func TestNoFailoverIfBackupUnhealthy(t *testing.T) {
	e := New(testSettings())
	now := time.Unix(1000, 0)
	p := healthy("eth0", RolePrimary)
	b := healthy("usb0", RoleBackup)
	e.SelectInitial(now, p, b)

	p.LossPct = 40
	b.LossPct = 50
	b.AvgLatency = 300 * time.Millisecond
	dec := e.Evaluate(now.Add(time.Second), p, b)
	if dec.Switch {
		t.Fatalf("must not switch to unhealthy backup, got %+v", dec)
	}
}

func TestFailoverWhenPrimaryDownEvenIfBackupDegradedButConnected(t *testing.T) {
	e := New(testSettings())
	now := time.Unix(1000, 0)
	p := healthy("eth0", RolePrimary)
	b := healthy("usb0", RoleBackup)
	e.SelectInitial(now, p, b)

	p.LinkUp = false
	b.LossPct = 40
	b.Connectivity = true
	dec := e.Evaluate(now.Add(time.Second), p, b)
	if !dec.Switch || dec.To != "usb0" {
		t.Fatalf("primary down should use backup with connectivity, got %+v", dec)
	}
}

func TestHysteresisCooldownAndRecoveryWindow(t *testing.T) {
	e := New(testSettings())
	now := time.Unix(1000, 0)
	p := healthy("eth0", RolePrimary)
	b := healthy("usb0", RoleBackup)
	e.SelectInitial(now, p, b)

	p.LinkUp = false
	dec := e.Evaluate(now.Add(time.Second), p, b)
	if !dec.Switch {
		t.Fatal("expected failover")
	}

	// Primary recovers immediately, but cooldown + recovery window must hold.
	p = healthy("eth0", RolePrimary)
	t1 := now.Add(10 * time.Second)
	if e.Evaluate(t1, p, b).Switch {
		t.Fatal("must not fail back during cooldown")
	}

	t2 := now.Add(40 * time.Second) // cooldown elapsed (failover at t+1, cooldown 30s)
	if e.Evaluate(t2, p, b).Switch {
		t.Fatal("must not fail back before recovery window")
	}

	t3 := now.Add(70 * time.Second) // primary healthy since t+10 => 60s later
	dec = e.Evaluate(t3, p, b)
	if !dec.Switch || dec.To != "eth0" {
		t.Fatalf("expected failback after recovery window, got %+v", dec)
	}
}

func TestRecoveryWindowResetsIfPrimaryFlaps(t *testing.T) {
	e := New(testSettings())
	now := time.Unix(1000, 0)
	p := healthy("eth0", RolePrimary)
	b := healthy("usb0", RoleBackup)
	e.SelectInitial(now, p, b)
	p.LinkUp = false
	if !e.Evaluate(now.Add(time.Second), p, b).Switch {
		t.Fatal("expected failover")
	}

	p = healthy("eth0", RolePrimary)
	e.Evaluate(now.Add(40*time.Second), p, b)

	p.LossPct = 50
	e.Evaluate(now.Add(50*time.Second), p, b)

	p = healthy("eth0", RolePrimary)
	if e.Evaluate(now.Add(80*time.Second), p, b).Switch {
		t.Fatal("recovery window should reset after primary flap")
	}
	dec := e.Evaluate(now.Add(141*time.Second), p, b)
	if !dec.Switch || dec.To != "eth0" {
		t.Fatalf("expected failback after continuous recovery, got %+v", dec)
	}
}

func TestManualOverrideIgnoresHealth(t *testing.T) {
	e := New(testSettings())
	now := time.Unix(1000, 0)
	p := healthy("eth0", RolePrimary)
	b := healthy("usb0", RoleBackup)
	e.SelectInitial(now, p, b)

	dec, err := e.ForceManual(now.Add(time.Second), "usb0")
	if err != nil {
		t.Fatal(err)
	}
	if !dec.Switch || e.Mode() != ModeManual || e.Active() != "usb0" {
		t.Fatalf("manual switch failed: %+v mode=%s active=%s", dec, e.Mode(), e.Active())
	}

	p.LinkUp = false
	if e.Evaluate(now.Add(2*time.Second), p, b).Switch {
		t.Fatal("manual mode must not auto-switch")
	}

	e.EnableAuto()
	if e.Mode() != ModeAuto {
		t.Fatal("expected auto mode")
	}
}

func TestResolveTargetAliases(t *testing.T) {
	e := New(testSettings())
	got, err := e.ResolveTarget("primary")
	if err != nil || got != "eth0" {
		t.Fatalf("primary alias: %s %v", got, err)
	}
	got, err = e.ResolveTarget("usb0")
	if err != nil || got != "usb0" {
		t.Fatalf("iface name: %s %v", got, err)
	}
	if _, err := e.ResolveTarget("wlan0"); err == nil {
		t.Fatal("expected error for unknown target")
	}
}

func TestSetBackupNameFollowsUSBReenumeration(t *testing.T) {
	e := New(testSettings())
	p := healthy("eth0", RolePrimary)
	p.LinkUp = false
	b := healthy("usb0", RoleBackup)
	e.SelectInitial(time.Unix(1, 0), p, b)
	if e.Active() != "usb0" {
		t.Fatalf("active=%s", e.Active())
	}
	e.SetBackupName("enxda0c7573d807")
	if e.Active() != "enxda0c7573d807" {
		t.Fatalf("active after rename=%s", e.Active())
	}
	got, err := e.ResolveTarget("backup")
	if err != nil || got != "enxda0c7573d807" {
		t.Fatalf("resolve backup=%s err=%v", got, err)
	}
}

func TestInitialSelectionPrefersBackupWhenPrimaryDown(t *testing.T) {
	e := New(testSettings())
	p := healthy("eth0", RolePrimary)
	p.LinkUp = false
	b := healthy("usb0", RoleBackup)
	e.SelectInitial(time.Unix(1, 0), p, b)
	if e.Active() != "usb0" {
		t.Fatalf("active=%s", e.Active())
	}
}

func TestThreeWANFailoverAndFailback(t *testing.T) {
	e := New(Settings{
		PrimaryName: "eth0", BackupName: "usb0", Chain: []string{"eth0", "wlan0", "usb0"},
		MinSamples: 5, LossThreshold: 20, LatencyThreshold: 150 * time.Millisecond,
		Cooldown: 30 * time.Second, RecoveryWindow: 60 * time.Second,
	})
	now := time.Unix(1000, 0)
	eth := healthy("eth0", RolePrimary)
	wlan := healthy("wlan0", RoleStandby)
	usb := healthy("usb0", RoleBackup)
	e.SelectInitialAll(now, []Snapshot{eth, wlan, usb})
	if e.Active() != "eth0" {
		t.Fatalf("active=%s", e.Active())
	}
	eth.LinkUp = false
	eth.Connectivity = false
	dec := e.EvaluateAll(now.Add(time.Second), []Snapshot{eth, wlan, usb})
	if !dec.Switch || dec.To != "wlan0" {
		t.Fatalf("expected failover to wlan0, got %+v", dec)
	}
	wlan.LinkUp = false
	wlan.Connectivity = false
	dec = e.EvaluateAll(now.Add(2*time.Second), []Snapshot{eth, wlan, usb})
	if !dec.Switch || dec.To != "usb0" {
		t.Fatalf("expected failover to usb0, got %+v", dec)
	}
	eth = healthy("eth0", RolePrimary)
	wlan = healthy("wlan0", RoleStandby)
	_ = e.EvaluateAll(now.Add(40*time.Second), []Snapshot{eth, wlan, usb})
	dec = e.EvaluateAll(now.Add(101*time.Second), []Snapshot{eth, wlan, usb})
	if !dec.Switch || dec.To != "eth0" {
		t.Fatalf("expected failback to eth0, got %+v active=%s", dec, e.Active())
	}
}
