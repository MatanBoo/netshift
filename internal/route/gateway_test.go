package route

import (
	"net"
	"testing"
)

func TestGatewayForLinkUnicastAndMultipath(t *testing.T) {
	unicast := []DefaultRouteView{
		{LinkIndex: 2, Gateway: net.ParseIP("192.168.1.1")},
		{LinkIndex: 3, Gateway: net.ParseIP("192.168.231.175")},
	}
	if gw := GatewayForLink(unicast, 2); gw == nil || gw.String() != "192.168.1.1" {
		t.Fatalf("unicast wifi gw=%v", gw)
	}

	multipathOnly := []DefaultRouteView{
		{
			Multipath: []PathHop{
				{LinkIndex: 2, Gateway: net.ParseIP("192.168.1.1")},
				{LinkIndex: 3, Gateway: net.ParseIP("192.168.231.175")},
			},
		},
	}
	if gw := GatewayForLink(multipathOnly, 2); gw == nil || gw.String() != "192.168.1.1" {
		t.Fatalf("multipath wifi gw=%v", gw)
	}
	if gw := GatewayForLink(multipathOnly, 3); gw == nil || gw.String() != "192.168.231.175" {
		t.Fatalf("multipath usb gw=%v", gw)
	}
	if gw := GatewayForLink(multipathOnly, 9); gw != nil {
		t.Fatalf("unknown link should have no gateway, got %v", gw)
	}
}

func TestGatewayForLinkPrefersUnicastOverMultipath(t *testing.T) {
	routes := []DefaultRouteView{
		{LinkIndex: 2, Gateway: net.ParseIP("192.168.1.1")},
		{Multipath: []PathHop{{LinkIndex: 2, Gateway: net.ParseIP("10.0.0.1")}}},
	}
	if gw := GatewayForLink(routes, 2); gw == nil || gw.String() != "192.168.1.1" {
		t.Fatalf("preferred unicast gw=%v", gw)
	}
}

func TestGatewayChangedDetectsDHCPRenewal(t *testing.T) {
	if GatewayChanged("192.168.42.129", net.ParseIP("192.168.42.129")) {
		t.Fatal("identical gateways should not count as a change")
	}
	if !GatewayChanged("192.168.42.129", net.ParseIP("192.168.42.1")) {
		t.Fatal("DHCP renew onto a new router must be detected")
	}
	if !GatewayChanged("", net.ParseIP("192.168.42.1")) {
		t.Fatal("missing current gateway should count as a change")
	}
}

func TestGatewayCacheRoundTrip(t *testing.T) {
	ResetGatewayCache()
	ForgetGateway("wlx-test")
	RememberGateway("wlx-test", net.ParseIP("192.168.1.1"))
	if gw := CachedGateway("wlx-test"); gw == nil || gw.String() != "192.168.1.1" {
		t.Fatalf("cached=%v", gw)
	}
	ForgetGateway("wlx-test")
	if gw := CachedGateway("wlx-test"); gw != nil {
		t.Fatalf("forgotten cache still %v", gw)
	}
}
