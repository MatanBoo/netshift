package route

import "testing"

func TestMemoryDropDefaultsRemovesStaleInterface(t *testing.T) {
	mem := &Memory{}
	if err := mem.Reconcile(
		Spec{Iface: "eth0", Metric: 100},
		Spec{Iface: "usb0", Metric: 500},
	); err != nil {
		t.Fatal(err)
	}
	if err := mem.DropDefaults("usb0"); err != nil {
		t.Fatal(err)
	}
	if len(mem.Specs) != 1 || mem.Specs[0].Iface != "eth0" {
		t.Fatalf("specs=%+v", mem.Specs)
	}
	for _, obs := range mem.Live {
		if obs.Iface == "usb0" {
			t.Fatalf("stale usb0 default remained: %+v", mem.Live)
		}
	}
	if err := DropRemoved(mem, "eth0"); err != nil {
		t.Fatal(err)
	}
	if mem.HasDefault() {
		t.Fatal("dropping the last managed default should clear the table")
	}
}
