package balance

import (
	"testing"
	"time"
)

func TestNormalizeModeAndPolicy(t *testing.T) {
	if NormalizeMode("") != ModeOff || NormalizeMode("AUTO") != ModeAuto || NormalizeMode("on") != ModeOn {
		t.Fatal("mode aliases")
	}
	p := NormalizePolicy(Policy{Mode: "on", Weights: map[string]int{"eth0": 0, "wlan0": 3}})
	if p.OverflowMbps != DefaultOverflowMbps || p.Cooldown != 30*time.Second {
		t.Fatalf("defaults=%+v", p)
	}
	if p.Weights["eth0"] != 1 || p.Weights["wlan0"] != 3 {
		t.Fatalf("weights=%v", p.Weights)
	}
}

func TestClassifyExcludesMeteredAndSaver(t *testing.T) {
	links := []Link{
		{Name: "eth0", Healthy: true, Active: true},
		{Name: "wlan0", Healthy: true},
		{Name: "usb0", Healthy: true, Cellular: true, Saver: true},
		{Name: "wwan0", Healthy: true, DataCap: true, Metered: true},
		{Name: "eth1", Down: true},
	}
	eligible, excluded := Classify(Policy{Mode: ModeOn}, links)
	if len(eligible) != 2 || eligible[0].Name != "eth0" || eligible[1].Name != "wlan0" {
		t.Fatalf("eligible=%v", namesOf(eligible))
	}
	got := map[string]string{}
	for _, ex := range excluded {
		got[ex.Name] = ex.Reason
	}
	if got["usb0"] != ReasonCellularSaver || got["wwan0"] != ReasonDataCap || got["eth1"] != ReasonDown {
		t.Fatalf("excluded=%v", got)
	}

	eligible, excluded = Classify(Policy{Mode: ModeOn, AllowMetered: true}, links)
	if len(eligible) != 4 {
		t.Fatalf("allow_metered eligible=%v excluded=%v", namesOf(eligible), excluded)
	}
}

func TestClassifyExcludesVirtualContainerInterfaces(t *testing.T) {
	eligible, excluded := Classify(Policy{Mode: ModeOn}, []Link{
		{Name: "eth0", Healthy: true, Active: true},
		{Name: "docker0", Healthy: true},
		{Name: "br-abc", Healthy: true},
		{Name: "virbr0", Healthy: true},
	})
	if len(eligible) != 1 || eligible[0].Name != "eth0" {
		t.Fatalf("eligible=%v", namesOf(eligible))
	}
	got := map[string]string{}
	for _, ex := range excluded {
		got[ex.Name] = ex.Reason
	}
	if got["docker0"] != ReasonVirtual || got["br-abc"] != ReasonVirtual || got["virbr0"] != ReasonVirtual {
		t.Fatalf("excluded=%v", got)
	}
}

func TestActiveMeteredLinkStaysEligible(t *testing.T) {
	eligible, _ := Classify(Policy{Mode: ModeOn}, []Link{
		{Name: "usb0", Healthy: true, Active: true, Cellular: true, Saver: true},
		{Name: "eth0", Healthy: true},
	})
	if len(eligible) != 2 {
		t.Fatalf("active cellular should remain eligible, got %v", namesOf(eligible))
	}
}

func TestOnModeSplitsAndDropsDegradedLink(t *testing.T) {
	eng := &Engine{}
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	policy := Policy{Mode: ModeOn, Weights: map[string]int{"eth0": 2, "wlan0": 1}}
	links := []Link{
		{Name: "eth0", Gateway: "192.168.1.1", Healthy: true, Active: true},
		{Name: "wlan0", Gateway: "192.168.2.1", Healthy: true},
	}
	dec := eng.Evaluate(now, policy, links, 1, 20, false)
	if !dec.Splitting || len(dec.Hops) != 2 || dec.Hops[0].Weight != 2 {
		t.Fatalf("on split=%+v", dec)
	}

	links[1].Healthy = false
	dec = eng.Evaluate(now.Add(time.Second), policy, links, 1, 20, false)
	if dec.Splitting || len(dec.Hops) != 0 {
		t.Fatalf("degraded link should drop to single path: %+v", dec)
	}
}

func TestAutoHysteresisAndCooldown(t *testing.T) {
	eng := &Engine{}
	start := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	policy := Policy{Mode: ModeAuto, OverflowMbps: 40, OverflowLatencyMs: 80, Cooldown: 10 * time.Second}
	links := []Link{
		{Name: "eth0", Healthy: true, Active: true, Gateway: "1.1.1.1"},
		{Name: "wlan0", Healthy: true, Gateway: "2.2.2.2"},
	}

	dec := eng.Evaluate(start, policy, links, 5, 20, false)
	if dec.Splitting {
		t.Fatal("calm auto must stay on primary")
	}

	dec = eng.Evaluate(start.Add(time.Second), policy, links, 50, 20, false)
	if dec.Splitting {
		t.Fatal("overflow must be sustained before splitting")
	}
	dec = eng.Evaluate(start.Add(DefaultSustain+time.Second), policy, links, 50, 20, false)
	if !dec.Splitting || dec.OverflowReason != "throughput" {
		t.Fatalf("expected sustained overflow split, got %+v", dec)
	}

	// Brief calm is not enough; cooldown must elapse.
	dec = eng.Evaluate(start.Add(DefaultSustain+2*time.Second), policy, links, 10, 20, false)
	if !dec.Splitting {
		t.Fatal("should hold split until cooldown")
	}
	dec = eng.Evaluate(start.Add(DefaultSustain+13*time.Second), policy, links, 10, 20, false)
	if dec.Splitting {
		t.Fatalf("cooldown should return to single primary: %+v", dec)
	}
}

func TestAutoLatencyUnderLoad(t *testing.T) {
	eng := &Engine{}
	start := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	policy := Policy{Mode: ModeAuto, OverflowMbps: 40, OverflowLatencyMs: 80, Cooldown: 5 * time.Second}
	links := []Link{
		{Name: "eth0", Healthy: true, Active: true},
		{Name: "wlan0", Healthy: true},
	}
	_ = eng.Evaluate(start, policy, links, 20, 120, false)
	dec := eng.Evaluate(start.Add(DefaultSustain), policy, links, 20, 120, false)
	if !dec.Splitting || dec.OverflowReason != "latency_under_load" {
		t.Fatalf("latency under load should split: %+v", dec)
	}
}

func TestOffAndPausedNeverSplit(t *testing.T) {
	eng := &Engine{}
	now := time.Now()
	links := []Link{{Name: "eth0", Healthy: true, Active: true}, {Name: "wlan0", Healthy: true}}
	if eng.Evaluate(now, Policy{Mode: ModeOff}, links, 100, 200, false).Splitting {
		t.Fatal("off must not split")
	}
	if eng.Evaluate(now, Policy{Mode: ModeOn}, links, 100, 200, true).Splitting {
		t.Fatal("paused/manual must not split")
	}
}
