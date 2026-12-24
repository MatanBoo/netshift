package route

import (
	"net"
	"testing"
)

func TestNormalizeAndReadyHops(t *testing.T) {
	hops := NormalizeHops([]Hop{
		{Iface: "eth0", Gateway: net.ParseIP("192.168.1.1"), Weight: 0},
		{Iface: "eth0", Weight: 4},
		{Iface: "wlan0", Gateway: net.ParseIP("192.168.2.1"), Weight: 3},
	})
	if len(hops) != 2 || hops[0].Weight != 1 || hops[1].Weight != 3 {
		t.Fatalf("hops=%+v", hops)
	}
	if MultipathReady(hops[:1]) {
		t.Fatal("single hop is not multipath")
	}
	if !MultipathReady(hops) {
		t.Fatal("two hops should be ready")
	}
}

func TestMemoryReconcilePlanMultipathAndFallback(t *testing.T) {
	mem := &Memory{}
	plan := Plan{
		Metric: 100,
		Multipath: []Hop{
			{Iface: "eth0", Gateway: net.ParseIP("192.168.1.1"), Weight: 1},
			{Iface: "wlan0", Gateway: net.ParseIP("192.168.2.1"), Weight: 2},
		},
		Specs: []Spec{
			{Iface: "eth0", Metric: 100},
			{Iface: "wlan0", Metric: 100},
			{Iface: "usb0", Metric: 500},
		},
	}
	if err := mem.ReconcilePlan(plan); err != nil {
		t.Fatal(err)
	}
	if len(mem.Multipath) != 2 || mem.MultipathMetric != 100 {
		t.Fatalf("multipath=%+v metric=%d", mem.Multipath, mem.MultipathMetric)
	}
	obs := mem.Observe()
	found := map[string]int{}
	for _, o := range obs {
		found[o.Iface] = o.Metric
	}
	if found["eth0"] != 100 || found["wlan0"] != 100 || found["usb0"] != 500 {
		t.Fatalf("observe=%v", found)
	}

	if err := mem.ReconcilePlan(Plan{Specs: []Spec{
		{Iface: "eth0", Gateway: net.ParseIP("192.168.1.1"), Metric: 100},
		{Iface: "usb0", Gateway: net.ParseIP("192.168.42.1"), Metric: 500},
	}}); err != nil {
		t.Fatal(err)
	}
	if len(mem.Multipath) != 0 {
		t.Fatalf("fallback should clear multipath: %+v", mem.Multipath)
	}
	if mem.Active.Iface != "eth0" || mem.Active.Metric != 100 {
		t.Fatalf("single active=%+v", mem.Active)
	}
	got := map[string]Spec{}
	for _, spec := range mem.Specs {
		got[spec.Iface] = spec
	}
	if got["eth0"].Gateway == nil || got["eth0"].Gateway.String() != "192.168.1.1" || got["eth0"].Metric != 100 {
		t.Fatalf("primary restore=%+v", got["eth0"])
	}
	if got["usb0"].Gateway == nil || got["usb0"].Gateway.String() != "192.168.42.1" || got["usb0"].Metric != 500 {
		t.Fatalf("backup restore=%+v", got["usb0"])
	}
}

func TestNeedsReconcileDetectsMultipathDrift(t *testing.T) {
	desired := []Spec{{Iface: "eth0", Metric: 100}, {Iface: "wlan0", Metric: 100}}
	if NeedsReconcile(desired, []Observed{{Iface: "eth0", Metric: 100}, {Iface: "wlan0", Metric: 100}}) {
		t.Fatal("matching ECMP metrics should be stable")
	}
	if !NeedsReconcile(desired, []Observed{{Iface: "eth0", Metric: 20100}, {Iface: "wlan0", Metric: 100}}) {
		t.Fatal("NM metric rewrite must trigger reconcile")
	}
}
