package vpn

import (
	"net"
	"testing"
)

func TestClassifyVPNInterfaces(t *testing.T) {
	cases := []struct {
		name, typ, driver, kind string
		vpn                     bool
	}{
		{"wg0", "wireguard", "wireguard", KindWireGuard, true},
		{"tun0", "tuntap", "tun", KindOpenVPN, true},
		{"tap0", "tuntap", "", KindOpenVPN, true},
		{"tailscale0", "", "", KindTailscale, true},
		{"nordlynx", "wireguard", "", KindWireGuard, true},
		{"proton0", "tuntap", "", KindOpenVPN, true},
		{"pvpnksintrf0", "", "", KindOpenVPN, true},
		{"mullvad-wg", "wireguard", "", KindWireGuard, true},
		{"wg-mullvad", "", "", KindWireGuard, true},
		{"zt0", "", "", KindTunnel, true},
		{"ppp0", "", "", "", false},
		{"ts0", "", "", KindTailscale, true},
		{"ipsec0", "xfrm", "", KindTunnel, true},
		{"xfrm0", "xfrm", "", KindTunnel, true},
		{"utun3", "", "", KindTunnel, true},
		{"custom0", "wireguard", "", KindWireGuard, true},
		{"eth0", "", "e1000e", "", false},
		{"wlan0", "", "iwlwifi", "", false},
		{"usb0", "", "rndis_host", "", false},
		{"docker0", "", "", "", false},
	}
	for _, tc := range cases {
		got := IsVPNInterface(tc.name, tc.typ, tc.driver)
		if got != tc.vpn {
			t.Errorf("IsVPNInterface(%s,%s,%s)=%v want %v", tc.name, tc.typ, tc.driver, got, tc.vpn)
		}
		if tc.vpn && Kind(tc.name, tc.typ, tc.driver) != tc.kind {
			t.Errorf("Kind(%s)=%s want %s", tc.name, Kind(tc.name, tc.typ, tc.driver), tc.kind)
		}
		if SkipWANDiscovery(tc.name, tc.typ, tc.driver) != tc.vpn {
			t.Errorf("SkipWANDiscovery(%s)=%v", tc.name, !tc.vpn)
		}
	}
}

func TestSplitDefaultAndProtectedRoutes(t *testing.T) {
	if !IsSplitDefaultCIDR("0.0.0.0/1") || !IsSplitDefaultCIDR("128.0.0.0/1") {
		t.Fatal("split-default CIDRs must be recognized")
	}
	if IsSplitDefaultCIDR("0.0.0.0/0") || IsSplitDefaultCIDR("10.0.0.0/8") {
		t.Fatal("ordinary prefixes must not look like VPN split-defaults")
	}
	_, split, _ := net.ParseCIDR("0.0.0.0/1")
	if !ProtectedRoute(254, split, "wg0", "wireguard", "") {
		t.Fatal("split-default on wg0 must be protected")
	}
	if !ProtectedRoute(52, nil, "tailscale0", "", "") {
		t.Fatal("non-main tables must be protected")
	}
	_, def, _ := net.ParseCIDR("0.0.0.0/0")
	if ProtectedRoute(254, def, "eth0", "", "") {
		t.Fatal("WAN default routes must remain manageable")
	}
}

func TestAnalyzeTailscaleOverlayVsExitNode(t *testing.T) {
	links := []LinkInfo{
		{Name: "eth0", Up: true},
		{Name: "tailscale0", Type: "wireguard", Up: true},
	}
	overlay := Analyze(links, []RouteInfo{
		{Table: 254, Dst: "0.0.0.0/0", Iface: "eth0", Default: true, Prefix: 0},
		{Table: 52, Dst: "100.64.0.0/10", Iface: "tailscale0", Prefix: 10},
	}, []RuleInfo{{Table: 52, Priority: 5270}})
	if overlay.FullTunnel {
		t.Fatalf("mesh-only tailscale must not be full-tunnel: %+v", overlay)
	}
	if !overlay.OverlayOnly || len(overlay.Interfaces) != 1 || overlay.Interfaces[0].Path != PathOverlay {
		t.Fatalf("overlay snapshot=%+v", overlay)
	}
	if ShouldPauseECMP(ModeAuto, overlay) {
		t.Fatal("auto must allow ECMP with mesh-only tailscale0")
	}
	if !ShouldPauseECMP(ModeProtect, overlay) {
		t.Fatal("protect must pause ECMP for any VPN")
	}

	exit := Analyze(links, []RouteInfo{
		{Table: 254, Dst: "0.0.0.0/0", Iface: "eth0", Default: true},
		{Table: 52, Dst: "0.0.0.0/0", Iface: "tailscale0", Default: true},
	}, []RuleInfo{{Table: 52, Priority: 5270}})
	if !exit.FullTunnel {
		t.Fatalf("exit-node tailscale must be full-tunnel: %+v", exit)
	}
	if !ShouldPauseECMP(ModeAuto, exit) {
		t.Fatal("auto must pause ECMP for a full-tunnel exit node")
	}
}

func TestAnalyzeFullTunnelVendors(t *testing.T) {
	cases := []struct {
		name  string
		links []LinkInfo
		rts   []RouteInfo
	}{
		{"wireguard", []LinkInfo{{Name: "wg0", Type: "wireguard", Up: true}, {Name: "eth0", Up: true}}, []RouteInfo{
			{Table: 254, Dst: "0.0.0.0/1", Iface: "wg0", Prefix: 1},
			{Table: 254, Dst: "128.0.0.0/1", Iface: "wg0", Prefix: 1},
			{Table: 254, Dst: "203.0.113.9/32", Iface: "eth0", Prefix: 32, Gateway: "192.168.1.1"},
		}},
		{"openvpn", []LinkInfo{{Name: "tun0", Type: "tuntap", Up: true}}, []RouteInfo{
			{Table: 254, Dst: "0.0.0.0/0", Iface: "tun0", Default: true},
		}},
		{"proton", []LinkInfo{{Name: "proton0", Type: "tuntap", Up: true}}, []RouteInfo{
			{Table: 254, Dst: "0.0.0.0/1", Iface: "proton0", Prefix: 1},
			{Table: 254, Dst: "128.0.0.0/1", Iface: "proton0", Prefix: 1},
		}},
		{"mullvad", []LinkInfo{{Name: "wg-mullvad", Type: "wireguard", Up: true}}, []RouteInfo{
			{Table: 254, Dst: "0.0.0.0/0", Iface: "wg-mullvad", Default: true},
		}},
		{"nordvpn", []LinkInfo{{Name: "nordlynx", Type: "wireguard", Up: true}}, []RouteInfo{
			{Table: 254, Dst: "0.0.0.0/1", Iface: "nordlynx", Prefix: 1},
			{Table: 254, Dst: "128.0.0.0/1", Iface: "nordlynx", Prefix: 1},
		}},
	}
	for _, tc := range cases {
		snap := Analyze(tc.links, tc.rts, nil)
		if !snap.FullTunnel {
			t.Errorf("%s should be full-tunnel: %+v", tc.name, snap)
		}
		if ShouldPauseECMP(ModeOff, snap) {
			t.Errorf("%s off mode must not pause ECMP", tc.name)
		}
		if !ShouldPauseECMP(ModeAuto, snap) {
			t.Errorf("%s auto mode must pause ECMP", tc.name)
		}
	}
}

func TestPlanAndApplyEndpointMigration(t *testing.T) {
	snap := Analyze(
		[]LinkInfo{{Name: "wg0", Type: "wireguard", Up: true}, {Name: "eth0", Up: true}, {Name: "usb0", Up: true}},
		[]RouteInfo{
			{Table: 254, Dst: "0.0.0.0/1", Iface: "wg0", Prefix: 1},
			{Table: 254, Dst: "128.0.0.0/1", Iface: "wg0", Prefix: 1},
			{Table: 254, Dst: "203.0.113.9/32", Iface: "eth0", Prefix: 32, Gateway: "192.168.1.1"},
		},
		nil,
	)
	table := &MemoryTable{Routes: []HostRoute{{
		Dest: net.ParseIP("203.0.113.9"), Iface: "eth0", Gateway: net.ParseIP("192.168.1.1"), Table: 254,
	}}}
	live, err := table.ListHostRoutes()
	if err != nil {
		t.Fatal(err)
	}
	planned := PlanMigration(ModeAuto, snap, "usb0", live, []string{"eth0", "usb0"}, Scope{})
	if len(planned) != 1 || planned[0].Iface != "usb0" {
		t.Fatalf("planned=%+v", planned)
	}
	migrated, err := ApplyMigration(table, planned, net.ParseIP("192.168.42.1"))
	if err != nil {
		t.Fatal(err)
	}
	if len(migrated) != 1 || migrated[0].Iface != "usb0" || migrated[0].Gateway != "192.168.42.1" || !migrated[0].Migrated {
		t.Fatalf("migrated=%+v", migrated)
	}
	if table.Routes[0].Iface != "usb0" {
		t.Fatalf("table=%+v", table.Routes)
	}
	if got := PlanMigration(ModeOff, snap, "usb0", live, []string{"eth0", "usb0"}, Scope{}); len(got) != 0 {
		t.Fatalf("off mode must not migrate: %+v", got)
	}

	live, err = table.ListHostRoutes()
	if err != nil {
		t.Fatal(err)
	}
	back := PlanMigration(ModeAuto, snap, "eth0", live, []string{"eth0", "usb0"}, Scope{})
	if len(back) != 1 || back[0].Iface != "eth0" {
		t.Fatalf("second failover planned=%+v", back)
	}
	if _, err := ApplyMigration(table, back, net.ParseIP("192.168.1.1")); err != nil {
		t.Fatal(err)
	}
	if len(table.Routes) != 1 || table.Routes[0].Iface != "eth0" {
		t.Fatalf("stale endpoint route leaked: %+v", table.Routes)
	}
}

func TestPlanMigrationSkipsLocalGatewayLoopbackAndLAN(t *testing.T) {
	snap := Analyze(
		[]LinkInfo{{Name: "wg0", Type: "wireguard", Up: true}, {Name: "eth0", Up: true}, {Name: "usb0", Up: true}},
		[]RouteInfo{
			{Table: 254, Dst: "0.0.0.0/1", Iface: "wg0", Prefix: 1},
			{Table: 254, Dst: "128.0.0.0/1", Iface: "wg0", Prefix: 1},
			{Table: 254, Dst: "203.0.113.9/32", Iface: "eth0", Prefix: 32, Gateway: "192.168.1.1"},
			{Table: 254, Dst: "192.168.1.1/32", Iface: "eth0", Prefix: 32},
			{Table: 254, Dst: "192.168.1.50/32", Iface: "eth0", Prefix: 32},
			{Table: 254, Dst: "127.0.0.1/32", Iface: "eth0", Prefix: 32},
		},
		nil,
	)
	_, lan, _ := net.ParseCIDR("192.168.1.0/24")
	scope := Scope{
		Local: []net.IP{net.ParseIP("192.168.1.10"), net.ParseIP("192.168.1.1")},
		Nets:  []*net.IPNet{lan},
	}
	routes := []HostRoute{
		{Dest: net.ParseIP("203.0.113.9"), Iface: "eth0", Gateway: net.ParseIP("192.168.1.1"), Table: 254},
		{Dest: net.ParseIP("192.168.1.1"), Iface: "eth0", Table: 254},
		{Dest: net.ParseIP("192.168.1.50"), Iface: "eth0", Table: 254},
		{Dest: net.ParseIP("127.0.0.1"), Iface: "eth0", Table: 254},
		{Dest: net.ParseIP("192.168.1.10"), Iface: "eth0", Table: 254},
	}
	planned := PlanMigration(ModeAuto, snap, "usb0", routes, []string{"eth0", "usb0"}, scope)
	if len(planned) != 1 || planned[0].Dest.String() != "203.0.113.9" {
		t.Fatalf("planned=%+v endpoints=%+v", planned, snap.Endpoints)
	}
	for _, ep := range snap.Endpoints {
		if ep.Dest == "127.0.0.1" {
			t.Fatalf("analyze listed loopback endpoint %+v", ep)
		}
	}
}

func TestProtectedNonMainAndSplitRoutesStayUntouched(t *testing.T) {
	_, splitLo, _ := net.ParseCIDR("0.0.0.0/1")
	_, splitHi, _ := net.ParseCIDR("128.0.0.0/1")
	_, host, _ := net.ParseCIDR("203.0.113.9/32")
	if !ProtectedRoute(254, splitLo, "wg0", "wireguard", "") || !ProtectedRoute(254, splitHi, "wg0", "wireguard", "") {
		t.Fatal("VPN split-defaults must be protected")
	}
	if !ProtectedRoute(51820, host, "eth0", "", "") {
		t.Fatal("WireGuard policy table must be protected")
	}
	if !ProtectedRoute(52, nil, "tailscale0", "", "") {
		t.Fatal("Tailscale table 52 must be protected")
	}
}
