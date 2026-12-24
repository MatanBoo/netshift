//go:build linux

package route

import (
	"net"
	"testing"

	"github.com/vishvananda/netlink"
)

func TestViewsFromNetlinkReadsMultipathNexthops(t *testing.T) {
	routes := []netlink.Route{
		{
			Dst: defaultDst(),
			MultiPath: []*netlink.NexthopInfo{
				{LinkIndex: 4, Gw: net.ParseIP("192.168.1.1")},
				{LinkIndex: 7, Gw: net.ParseIP("192.168.231.175")},
			},
		},
	}
	views := ViewsFromNetlink(routes)
	if gw := GatewayForLink(views, 4); gw == nil || gw.String() != "192.168.1.1" {
		t.Fatalf("wifi gw=%v views=%+v", gw, views)
	}
	if gw := GatewayForLink(views, 7); gw == nil || gw.String() != "192.168.231.175" {
		t.Fatalf("usb gw=%v", gw)
	}
}

func TestHasGatewayWhenOnlyMultipathDefaultExists(t *testing.T) {
	routes := []netlink.Route{
		{
			Dst:       nil, // kernel default destination
			LinkIndex: 0,
			Gw:        nil,
			MultiPath: []*netlink.NexthopInfo{
				{LinkIndex: 11, Gw: net.ParseIP("192.168.1.1")},
				{LinkIndex: 12, Gw: net.ParseIP("192.168.231.175")},
			},
		},
	}
	views := ViewsFromNetlink(routes)
	wifi := GatewayForLink(views, 11)
	usb := GatewayForLink(views, 12)
	if wifi == nil || usb == nil {
		t.Fatalf("multipath-only table must still report has_gateway: wifi=%v usb=%v", wifi, usb)
	}
}
