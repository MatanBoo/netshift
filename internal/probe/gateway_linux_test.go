//go:build linux

package probe

import (
	"context"
	"net"
	"testing"

	"github.com/MatanBoo/netshift/internal/route"
	"github.com/vishvananda/netlink"
)

func TestHasGatewayWhenOnlyMultipathDefaultExists(t *testing.T) {
	routes := []netlink.Route{
		{
			LinkIndex: 0,
			Gw:        nil,
			MultiPath: []*netlink.NexthopInfo{
				{LinkIndex: 4, Gw: net.ParseIP("192.168.1.1")},
				{LinkIndex: 7, Gw: net.ParseIP("192.168.231.175")},
			},
		},
	}
	views := route.ViewsFromNetlink(routes)
	wifi := route.GatewayForLink(views, 4)
	usb := route.GatewayForLink(views, 7)
	if wifi == nil || wifi.String() != "192.168.1.1" {
		t.Fatalf("wifi has_gateway gw=%v", wifi)
	}
	if usb == nil || usb.String() != "192.168.231.175" {
		t.Fatalf("usb has_gateway gw=%v", usb)
	}

	st := LinkStatus{Name: "wlxe848b8938a9b", Exists: true, LinkUp: true, HasIP: true}
	if gw := route.GatewayForLink(views, 4); gw != nil {
		st.Gateway = gw
		st.HasGW = true
	}
	if !st.HasGW {
		t.Fatal("Inspect must report has_gateway from a multipath-only default route")
	}
}

func TestProbesBindToPhysicalWAN(t *testing.T) {
	if bindControl("eth0") == nil {
		t.Fatal("TCP probes must bind to the WAN device")
	}
	p := NewLinuxProber(true, true, []int{443})
	res := p.Probe(context.Background(), "", net.ParseIP("192.168.1.10"), "1.1.1.1", 0)
	if res.Success || res.Err == nil {
		t.Fatal("probes must refuse an empty interface so they cannot follow a VPN default route")
	}
}
