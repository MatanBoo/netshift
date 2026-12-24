package route

import (
	"context"
	"testing"
	"time"
)

func TestNeedsReconcileDetectsMetricDrift(t *testing.T) {
	desired := []Spec{
		{Iface: "eth0", Metric: 100},
		{Iface: "usb0", Metric: 500},
	}
	if NeedsReconcile(desired, []Observed{{Iface: "eth0", Metric: 100}, {Iface: "usb0", Metric: 500}}) {
		t.Fatal("matching metrics should not reconcile")
	}
	if !NeedsReconcile(desired, []Observed{{Iface: "eth0", Metric: 600}, {Iface: "usb0", Metric: 500}}) {
		t.Fatal("expected drift on eth0")
	}
	if NeedsReconcile(desired, []Observed{{Iface: "usb0", Metric: 500}}) {
		t.Fatal("missing iface should be ignored")
	}
}

func TestMemoryDriftAndReconcile(t *testing.T) {
	mem := &Memory{}
	specs := []Spec{{Iface: "eth0", Metric: 100}, {Iface: "usb0", Metric: 500}}
	if err := mem.Reconcile(specs...); err != nil {
		t.Fatal(err)
	}
	if Drifted(mem, specs...) {
		t.Fatal("fresh reconcile should not drift")
	}
	mem.Live = []Observed{{Iface: "eth0", Metric: 20100}, {Iface: "usb0", Metric: 500}}
	if !Drifted(mem, specs...) {
		t.Fatal("expected injected NM drift")
	}
	if err := mem.Reconcile(specs...); err != nil {
		t.Fatal(err)
	}
	if Drifted(mem, specs...) {
		t.Fatal("reconcile should clear drift")
	}
}

func TestDebounceCoalescesAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in := make(chan struct{}, 4)
	out := make(chan struct{}, 1)
	go Debounce(ctx, in, 20*time.Millisecond, out)
	in <- struct{}{}
	in <- struct{}{}
	in <- struct{}{}
	select {
	case <-out:
	case <-time.After(time.Second):
		t.Fatal("debounce did not emit")
	}
	select {
	case <-out:
		t.Fatal("burst should coalesce to one event")
	case <-time.After(40 * time.Millisecond):
	}
	cancel()
}
