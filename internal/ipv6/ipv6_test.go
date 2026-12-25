package ipv6

import (
	"net"
	"testing"

	"github.com/MatanBoo/netshift/internal/route"
)

func TestNormalizeAndValidMode(t *testing.T) {
	if NormalizeMode("") != ModeAuto || NormalizeMode("OFF") != ModeOff {
		t.Fatalf("normalize auto/off failed")
	}
	if !ValidMode("auto") || !ValidMode("off") || ValidMode("protect") {
		t.Fatal("valid mode mismatch")
	}
}

func TestDualStackMetricSwitch(t *testing.T) {
	route.ResetGateway6Cache()
	table := dualStackTable()
	mgr := NewWithTable(table)
	req := ApplyRequest{
		Mode:   ModeAuto,
		Active: "eth0",
		WANs:   []WANMetric{{Name: "eth0", Metric: 100}, {Name: "usb0", Metric: 500}},
	}
	if err := mgr.Apply(req); err != nil {
		t.Fatal(err)
	}
	if table.Link("eth0").Metric != 100 || table.Link("usb0").Metric != 500 {
		t.Fatalf("primary metrics eth0=%d usb0=%d", table.Link("eth0").Metric, table.Link("usb0").Metric)
	}
	if !table.Link("eth0").HasDefault || !table.Link("usb0").HasDefault {
		t.Fatal("both WANs should keep IPv6 defaults")
	}

	req.Active = "usb0"
	req.WANs = []WANMetric{{Name: "eth0", Metric: 500}, {Name: "usb0", Metric: 100}}
	if err := mgr.Apply(req); err != nil {
		t.Fatal(err)
	}
	if table.Link("eth0").Metric != 500 || table.Link("usb0").Metric != 100 {
		t.Fatalf("failover metrics eth0=%d usb0=%d", table.Link("eth0").Metric, table.Link("usb0").Metric)
	}
	st := mgr.Status()
	if !st.Available || st.Mode != ModeAuto {
		t.Fatalf("status=%+v", st)
	}
}

func TestPrimaryIPv6BackupIPv4OnlySuppressAndRestore(t *testing.T) {
	route.ResetGateway6Cache()
	table := &MemoryTable{Links: map[string]*MemoryLink{
		"eth0": {
			Name: "eth0", GlobalAddr: net.ParseIP("2001:db8:1::10"),
			Gateway: net.ParseIP("fe80::1"), HasDefault: true, Metric: 100,
		},
		"usb0": {Name: "usb0"},
	}}
	mgr := NewWithTable(table)
	if err := mgr.Apply(ApplyRequest{
		Mode: ModeAuto, Active: "eth0",
		WANs: []WANMetric{{Name: "eth0", Metric: 100}, {Name: "usb0", Metric: 500}},
	}); err != nil {
		t.Fatal(err)
	}
	if !table.Link("eth0").HasDefault {
		t.Fatal("primary IPv6 default should stay while primary is active")
	}

	if err := mgr.Apply(ApplyRequest{
		Mode: ModeAuto, Active: "usb0",
		WANs: []WANMetric{{Name: "eth0", Metric: 500}, {Name: "usb0", Metric: 100}},
	}); err != nil {
		t.Fatal(err)
	}
	if table.Link("eth0").HasDefault {
		t.Fatal("dead primary IPv6 default should be suppressed while IPv4-only backup is active")
	}
	st := mgr.Status()
	found := false
	for _, iface := range st.Interfaces {
		if iface.Name == "eth0" {
			found = true
			if !iface.Suppressed || iface.DefaultActive {
				t.Fatalf("eth0 status=%+v", iface)
			}
			if iface.Gateway != "fe80::1" {
				t.Fatalf("remembered gateway=%s", iface.Gateway)
			}
		}
	}
	if !found {
		t.Fatal("missing eth0 ipv6 status")
	}

	if err := mgr.Apply(ApplyRequest{
		Mode: ModeAuto, Active: "eth0",
		WANs: []WANMetric{{Name: "eth0", Metric: 100}, {Name: "usb0", Metric: 500}},
	}); err != nil {
		t.Fatal(err)
	}
	got := table.Link("eth0")
	if !got.HasDefault || got.Gateway.String() != "fe80::1" || got.Metric != 100 {
		t.Fatalf("restore failed: %+v", got)
	}
}

func TestIPv4OnlyNoop(t *testing.T) {
	route.ResetGateway6Cache()
	table := &MemoryTable{Links: map[string]*MemoryLink{
		"eth0": {Name: "eth0"},
		"usb0": {Name: "usb0"},
	}}
	mgr := NewWithTable(table)
	if err := mgr.Apply(ApplyRequest{
		Mode: ModeAuto, Active: "eth0",
		WANs: []WANMetric{{Name: "eth0", Metric: 100}, {Name: "usb0", Metric: 500}},
	}); err != nil {
		t.Fatal(err)
	}
	if len(table.Ops) != 0 {
		t.Fatalf("ipv4-only host mutated routes: %v", table.Ops)
	}
	st := mgr.Status()
	if st.Available {
		t.Fatalf("available should be false on ipv4-only hosts: %+v", st)
	}
}

func TestProtectVPNAndContainerRoutes(t *testing.T) {
	route.ResetGateway6Cache()
	table := dualStackTable()
	table.Links["tailscale0"] = &MemoryLink{
		Name: "tailscale0", Gateway: net.ParseIP("fe80::9"), HasDefault: true, Metric: 50,
	}
	table.Links["wg0"] = &MemoryLink{
		Name: "wg0", Gateway: net.ParseIP("fe80::8"), HasDefault: true, Metric: 40,
	}
	table.Links["docker0"] = &MemoryLink{
		Name: "docker0", Gateway: net.ParseIP("fe80::7"), HasDefault: true, Metric: 30,
	}
	table.Links["br-lan"] = &MemoryLink{
		Name: "br-lan", Gateway: net.ParseIP("fe80::6"), HasDefault: true, Metric: 20,
	}
	mgr := NewWithTable(table)
	if err := mgr.Apply(ApplyRequest{
		Mode: ModeAuto, Active: "usb0",
		WANs: []WANMetric{
			{Name: "eth0", Metric: 500},
			{Name: "usb0", Metric: 100},
			{Name: "tailscale0", Metric: 100},
			{Name: "wg0", Metric: 100},
			{Name: "docker0", Metric: 100},
			{Name: "br-lan", Metric: 100},
		},
	}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tailscale0", "wg0", "docker0", "br-lan"} {
		link := table.Link(name)
		if !link.HasDefault {
			t.Fatalf("%s default was removed", name)
		}
	}
	if table.Link("tailscale0").Metric != 50 || table.Link("docker0").Metric != 30 {
		t.Fatal("protected metrics were rewritten")
	}
}

func TestModeOffLeavesRoutesAlone(t *testing.T) {
	route.ResetGateway6Cache()
	table := dualStackTable()
	mgr := NewWithTable(table)
	if err := mgr.Apply(ApplyRequest{
		Mode: ModeOff, Active: "usb0",
		WANs: []WANMetric{{Name: "eth0", Metric: 500}, {Name: "usb0", Metric: 100}},
	}); err != nil {
		t.Fatal(err)
	}
	if table.Link("eth0").Metric != 100 || table.Link("usb0").Metric != 200 {
		t.Fatalf("mode off changed metrics eth0=%d usb0=%d", table.Link("eth0").Metric, table.Link("usb0").Metric)
	}
	if len(table.Ops) != 0 {
		t.Fatalf("mode off mutated routes: %v", table.Ops)
	}
}

func TestModeOffRestoresSuppressed(t *testing.T) {
	route.ResetGateway6Cache()
	table := &MemoryTable{Links: map[string]*MemoryLink{
		"eth0": {
			Name: "eth0", GlobalAddr: net.ParseIP("2001:db8:1::10"),
			Gateway: net.ParseIP("fe80::1"), HasDefault: true, Metric: 1024,
		},
		"usb0": {Name: "usb0"},
	}}
	mgr := NewWithTable(table)
	if err := mgr.Apply(ApplyRequest{
		Mode: ModeAuto, Active: "usb0",
		WANs: []WANMetric{{Name: "eth0", Metric: 500}, {Name: "usb0", Metric: 100}},
	}); err != nil {
		t.Fatal(err)
	}
	if table.Link("eth0").HasDefault {
		t.Fatal("expected suppression before mode off")
	}
	if err := mgr.Apply(ApplyRequest{
		Mode: ModeOff, Active: "usb0",
		WANs: []WANMetric{{Name: "eth0", Metric: 500}, {Name: "usb0", Metric: 100}},
	}); err != nil {
		t.Fatal(err)
	}
	got := table.Link("eth0")
	if !got.HasDefault || got.Gateway.String() != "fe80::1" {
		t.Fatalf("mode off did not restore suppressed default: %+v", got)
	}
}

func TestRestoreOnShutdown(t *testing.T) {
	route.ResetGateway6Cache()
	table := &MemoryTable{Links: map[string]*MemoryLink{
		"eth0": {
			Name: "eth0", Gateway: net.ParseIP("fe80::1"), HasDefault: true, Metric: 100,
		},
		"usb0": {Name: "usb0"},
	}}
	mgr := NewWithTable(table)
	if err := mgr.Apply(ApplyRequest{
		Mode: ModeAuto, Active: "usb0",
		WANs: []WANMetric{{Name: "eth0", Metric: 500}, {Name: "usb0", Metric: 100}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Restore(); err != nil {
		t.Fatal(err)
	}
	if !table.Link("eth0").HasDefault {
		t.Fatal("shutdown restore failed")
	}
}

func TestProtectedRouteHelpers(t *testing.T) {
	_, ll, _ := net.ParseCIDR("fe80::/64")
	if !ProtectedRoute(254, ll, "eth0", "", "") {
		t.Fatal("link-local routes must be protected")
	}
	_, split, _ := net.ParseCIDR("::/1")
	if !ProtectedRoute(254, split, "eth0", "", "") {
		t.Fatal("ipv6 split-default must be protected")
	}
	_, def, _ := net.ParseCIDR("::/0")
	if ProtectedRoute(254, def, "eth0", "", "") {
		t.Fatal("managed WAN default should not be protected")
	}
	if !ProtectedRoute(254, def, "tun0", "tun", "") {
		t.Fatal("vpn default must be protected")
	}
	if !ProtectedRoute(52, def, "eth0", "", "") {
		t.Fatal("non-main tables must be protected")
	}
}

func dualStackTable() *MemoryTable {
	return &MemoryTable{Links: map[string]*MemoryLink{
		"eth0": {
			Name: "eth0", GlobalAddr: net.ParseIP("2001:db8:1::10"),
			Gateway: net.ParseIP("fe80::1"), HasDefault: true, Metric: 100,
		},
		"usb0": {
			Name: "usb0", GlobalAddr: net.ParseIP("2001:db8:2::10"),
			Gateway: net.ParseIP("fe80::2"), HasDefault: true, Metric: 200,
		},
	}}
}
