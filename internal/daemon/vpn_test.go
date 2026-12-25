package daemon

import (
	"net"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/vpn"
)

func TestVPNAutoAllowsECMPWithTailscaleOverlay(t *testing.T) {
	d, mem := harmonyDaemon(t)
	d.SetVPNScanner(vpn.StaticScanner{Snap: vpn.Analyze(
		[]vpn.LinkInfo{{Name: "eth0", Up: true}, {Name: "usb0", Up: true}, {Name: "tailscale0", Up: true}},
		[]vpn.RouteInfo{
			{Table: 254, Dst: "0.0.0.0/0", Iface: "eth0", Default: true},
			{Table: 52, Dst: "100.64.0.0/10", Iface: "tailscale0", Prefix: 10},
		},
		[]vpn.RuleInfo{{Table: 52, Priority: 5270}},
	)})
	mode := "on"
	allow := true
	if err := d.UpdateLoadBalance(api.LoadBalanceRequest{Mode: &mode, AllowMetered: &allow}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 24, 16, 0, 0, 0, time.UTC)
	d.SetClock(func() time.Time { return now })
	d.mu.Lock()
	d.primary.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.1.1")}
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.42.1")}
	addHealthy(d, now)
	d.mu.Unlock()
	d.evaluate(now.Add(6 * time.Second))
	st := d.Status()
	if st.VPN.OverlayOnly != true || st.VPN.PauseECMP {
		t.Fatalf("overlay tailscale should not pause ECMP: %+v", st.VPN)
	}
	if !st.LoadBalance.Splitting || len(mem.Multipath) < 2 {
		t.Fatalf("expected ECMP with mesh tailscale status=%+v hops=%+v", st.LoadBalance, mem.Multipath)
	}
}

func TestVPNAutoPausesECMPForFullTunnel(t *testing.T) {
	d, mem := harmonyDaemon(t)
	d.SetVPNScanner(vpn.StaticScanner{Snap: vpn.Analyze(
		[]vpn.LinkInfo{{Name: "eth0", Up: true}, {Name: "usb0", Up: true}, {Name: "tun0", Type: "tuntap", Up: true}},
		[]vpn.RouteInfo{
			{Table: 254, Dst: "0.0.0.0/1", Iface: "tun0", Prefix: 1},
			{Table: 254, Dst: "128.0.0.0/1", Iface: "tun0", Prefix: 1},
		},
		nil,
	)})
	mode := "on"
	allow := true
	if err := d.UpdateLoadBalance(api.LoadBalanceRequest{Mode: &mode, AllowMetered: &allow}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 24, 16, 0, 0, 0, time.UTC)
	d.SetClock(func() time.Time { return now })
	d.mu.Lock()
	d.primary.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.1.1")}
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.42.1")}
	addHealthy(d, now)
	d.mu.Unlock()
	d.evaluate(now.Add(6 * time.Second))
	st := d.Status()
	if !st.VPN.FullTunnel || !st.VPN.PauseECMP || st.VPN.Reason != "vpn_protect" {
		t.Fatalf("full-tunnel vpn status=%+v", st.VPN)
	}
	if st.LoadBalance.Splitting || st.LoadBalance.OverflowReason != "vpn_protect" {
		t.Fatalf("ECMP should pause: %+v", st.LoadBalance)
	}
	if len(mem.Multipath) != 0 {
		t.Fatalf("multipath installed during vpn protect: %+v", mem.Multipath)
	}
}

func TestVPNProtectPausesForAnyTunnelAndOffAllowsECMP(t *testing.T) {
	d, mem := harmonyDaemon(t)
	d.SetVPNScanner(vpn.StaticScanner{Snap: vpn.Analyze(
		[]vpn.LinkInfo{{Name: "eth0", Up: true}, {Name: "usb0", Up: true}, {Name: "tailscale0", Up: true}},
		[]vpn.RouteInfo{{Table: 254, Dst: "0.0.0.0/0", Iface: "eth0", Default: true}},
		nil,
	)})
	if err := d.SetVPNMode("protect"); err != nil {
		t.Fatal(err)
	}
	mode := "on"
	allow := true
	if err := d.UpdateLoadBalance(api.LoadBalanceRequest{Mode: &mode, AllowMetered: &allow}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 24, 16, 0, 0, 0, time.UTC)
	d.SetClock(func() time.Time { return now })
	d.mu.Lock()
	d.primary.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.1.1")}
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.42.1")}
	addHealthy(d, now)
	d.mu.Unlock()
	d.evaluate(now.Add(6 * time.Second))
	if d.Status().LoadBalance.Splitting {
		t.Fatal("protect mode must pause ECMP for overlay tailscale")
	}

	if err := d.SetVPNMode("off"); err != nil {
		t.Fatal(err)
	}
	d.evaluate(now.Add(7 * time.Second))
	st := d.Status()
	if st.VPN.Mode != "off" || st.VPN.PauseECMP {
		t.Fatalf("off mode vpn=%+v", st.VPN)
	}
	if !st.LoadBalance.Splitting || len(mem.Multipath) < 2 {
		t.Fatalf("off mode should allow ECMP status=%+v hops=%+v", st.LoadBalance, mem.Multipath)
	}
}

func TestVPNEndpointMigrationOnSwitch(t *testing.T) {
	d, _ := harmonyDaemon(t)
	table := &vpn.MemoryTable{Routes: []vpn.HostRoute{{
		Dest: net.ParseIP("203.0.113.9"), Iface: "eth0", Gateway: net.ParseIP("192.168.1.1"), Table: 254,
	}}}
	d.SetVPNTable(table)
	d.SetVPNScanner(vpn.StaticScanner{Snap: vpn.Analyze(
		[]vpn.LinkInfo{{Name: "wg0", Type: "wireguard", Up: true}, {Name: "eth0", Up: true}, {Name: "usb0", Up: true}},
		[]vpn.RouteInfo{
			{Table: 254, Dst: "0.0.0.0/1", Iface: "wg0", Prefix: 1},
			{Table: 254, Dst: "128.0.0.0/1", Iface: "wg0", Prefix: 1},
			{Table: 254, Dst: "203.0.113.9/32", Iface: "eth0", Prefix: 32, Gateway: "192.168.1.1"},
		},
		nil,
	)})
	d.mu.Lock()
	d.primary.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.1.1"), Address: parseIP("192.168.1.10")}
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.42.1"), Address: parseIP("192.168.42.10")}
	d.mu.Unlock()
	if err := d.Switch("usb0"); err != nil {
		t.Fatal(err)
	}
	if table.Routes[0].Iface != "usb0" {
		t.Fatalf("endpoint route not migrated: %+v", table.Routes[0])
	}
	if table.Routes[0].Gateway == nil || table.Routes[0].Gateway.String() != "192.168.42.1" {
		t.Fatalf("endpoint gateway=%v", table.Routes[0].Gateway)
	}
	st := d.Status()
	if len(st.VPN.Endpoints) == 0 || !st.VPN.Endpoints[0].Migrated {
		t.Fatalf("status endpoints=%+v", st.VPN.Endpoints)
	}
}

func TestVPNEndpointMigrationSkipsLANAndSurvivesRestartSync(t *testing.T) {
	d, routes := harmonyDaemon(t)
	table := &vpn.MemoryTable{Routes: []vpn.HostRoute{
		{Dest: net.ParseIP("203.0.113.9"), Iface: "eth0", Gateway: net.ParseIP("192.168.1.1"), Table: 254},
		{Dest: net.ParseIP("192.168.1.50"), Iface: "eth0", Gateway: net.ParseIP("192.168.1.1"), Table: 254},
		{Dest: net.ParseIP("192.168.1.1"), Iface: "eth0", Table: 254},
		{Dest: net.ParseIP("127.0.0.1"), Iface: "eth0", Table: 254},
	}}
	d.SetVPNTable(table)
	d.SetVPNScanner(vpn.StaticScanner{Snap: vpn.Analyze(
		[]vpn.LinkInfo{{Name: "wg0", Type: "wireguard", Up: true}, {Name: "eth0", Up: true}, {Name: "usb0", Up: true}},
		[]vpn.RouteInfo{
			{Table: 254, Dst: "0.0.0.0/1", Iface: "wg0", Prefix: 1},
			{Table: 254, Dst: "128.0.0.0/1", Iface: "wg0", Prefix: 1},
			{Table: 254, Dst: "203.0.113.9/32", Iface: "eth0", Prefix: 32, Gateway: "192.168.1.1"},
			{Table: 254, Dst: "192.168.1.50/32", Iface: "eth0", Prefix: 32},
		},
		nil,
	)})
	d.mu.Lock()
	d.primary.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.1.1"), Address: parseIP("192.168.1.10"), Mask: net.CIDRMask(24, 32)}
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.42.1"), Address: parseIP("192.168.42.10"), Mask: net.CIDRMask(24, 32)}
	d.mu.Unlock()
	if err := d.Switch("usb0"); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, rt := range table.Routes {
		got[rt.Dest.String()] = rt.Iface
	}
	if got["203.0.113.9"] != "usb0" {
		t.Fatalf("vpn endpoint not migrated: %+v", table.Routes)
	}
	if got["192.168.1.50"] != "eth0" || got["192.168.1.1"] != "eth0" || got["127.0.0.1"] != "eth0" {
		t.Fatalf("local routes were rewritten: %+v", table.Routes)
	}

	restarted := New(testConfigWithState(d.cfg.StateFile), d.log, d.checker, d.prober, routes)
	isolateVPN(restarted)
	restarted.SetVPNTable(table)
	restarted.SetVPNScanner(vpn.StaticScanner{Snap: vpn.Analyze(
		[]vpn.LinkInfo{{Name: "wg0", Type: "wireguard", Up: true}, {Name: "eth0", Up: true}, {Name: "usb0", Up: true}},
		[]vpn.RouteInfo{
			{Table: 254, Dst: "0.0.0.0/1", Iface: "wg0", Prefix: 1},
			{Table: 254, Dst: "128.0.0.0/1", Iface: "wg0", Prefix: 1},
			{Table: 254, Dst: "203.0.113.9/32", Iface: "usb0", Prefix: 32, Gateway: "192.168.42.1"},
		},
		nil,
	)})
	restarted.mu.Lock()
	restarted.primary.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.1.1"), Address: parseIP("192.168.1.10"), Mask: net.CIDRMask(24, 32)}
	restarted.backup.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.42.1"), Address: parseIP("192.168.42.10"), Mask: net.CIDRMask(24, 32)}
	restarted.mu.Unlock()
	if err := restarted.Switch("eth0"); err != nil {
		t.Fatal(err)
	}
	if table.Routes[0].Iface != "eth0" {
		t.Fatalf("restart failover left stale endpoint: %+v", table.Routes)
	}
}

func TestSetVPNModePersists(t *testing.T) {
	d, routes := harmonyDaemon(t)
	if err := d.SetVPNMode("protect"); err != nil {
		t.Fatal(err)
	}
	if d.Status().VPN.Mode != "protect" {
		t.Fatalf("mode=%s", d.Status().VPN.Mode)
	}
	restarted := New(testConfigWithState(d.cfg.StateFile), d.log, d.checker, d.prober, routes)
	if err := restarted.LoadRuntimeState(); err != nil {
		t.Fatal(err)
	}
	if restarted.Status().VPN.Mode != "protect" {
		t.Fatalf("persisted mode=%s", restarted.Status().VPN.Mode)
	}
}
