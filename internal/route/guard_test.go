package route

import (
	"errors"
	"net"
	"testing"
)

type failingManager struct {
	Memory
	failApply bool
}

func (f *failingManager) Apply(specs ...Spec) error {
	return f.Reconcile(specs...)
}

func (f *failingManager) Reconcile(specs ...Spec) error {
	if f.failApply {
		f.Live = nil
		f.Specs = nil
		f.Active = Spec{}
		return errors.New("route replace failed")
	}
	return f.Memory.Reconcile(specs...)
}

func TestEnsureDefaultRestoresAfterFailedReconcile(t *testing.T) {
	mgr := &failingManager{}
	primary := Spec{Iface: "eth0", Gateway: net.ParseIP("192.168.1.1"), Metric: 100}
	if err := mgr.Reconcile(primary); err != nil {
		t.Fatal(err)
	}
	if !mgr.HasDefault() {
		t.Fatal("expected a default after the initial apply")
	}

	mgr.failApply = true
	if err := mgr.Reconcile(Spec{Iface: "usb0", Gateway: net.ParseIP("192.168.42.129"), Metric: 100}); err == nil {
		t.Fatal("expected reconcile failure")
	}
	if mgr.HasDefault() {
		t.Fatal("failed reconcile cleared the simulated default")
	}
	mgr.failApply = false
	if err := GuardPlan(mgr, primary); err != nil {
		t.Fatal(err)
	}
	if !mgr.HasDefault() {
		t.Fatal("guard must restore a default route when a WAN gateway is available")
	}
	if mgr.Active.Iface != "eth0" {
		t.Fatalf("restored iface=%s", mgr.Active.Iface)
	}
}

func TestGuardPlanNoopWhenDefaultExists(t *testing.T) {
	mgr := &Memory{}
	spec := Spec{Iface: "eth0", Gateway: net.ParseIP("10.0.0.1"), Metric: 100}
	if err := mgr.Reconcile(spec); err != nil {
		t.Fatal(err)
	}
	calls := mgr.Calls
	if err := GuardPlan(mgr, spec); err != nil {
		t.Fatal(err)
	}
	if mgr.Calls != calls {
		t.Fatalf("guard should not rewrite an existing default, calls %d -> %d", calls, mgr.Calls)
	}
}

func TestMemoryEnsureDefaultNoSpecs(t *testing.T) {
	mgr := &Memory{}
	if err := mgr.EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	if mgr.HasDefault() {
		t.Fatal("no specs means no default can be invented")
	}
}
