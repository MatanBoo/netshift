package route

import (
	"net"
	"testing"
)

func TestIPv6GatewayCacheKeepsLinkLocal(t *testing.T) {
	ResetGateway6Cache()
	RememberGateway6("eth0", net.ParseIP("fe80::1"))
	got := CachedGateway6("eth0")
	if got == nil || got.String() != "fe80::1" {
		t.Fatalf("cached gw=%v", got)
	}
	RememberGateway6("eth0", net.ParseIP("192.168.1.1"))
	got = CachedGateway6("eth0")
	if got == nil || got.String() != "fe80::1" {
		t.Fatalf("ipv4 must not overwrite ipv6 cache, got %v", got)
	}
	ForgetGateway6("eth0")
	if CachedGateway6("eth0") != nil {
		t.Fatal("expected forgotten ipv6 gateway")
	}
}

func TestIPv6DefaultAndLinkLocalHelpers(t *testing.T) {
	_, def, _ := net.ParseCIDR("::/0")
	if !IsIPv6Default(def) || !IsIPv6Default(nil) {
		t.Fatal("::/0 should be treated as default")
	}
	_, ll, _ := net.ParseCIDR("fe80::/64")
	if IsIPv6Default(ll) {
		t.Fatal("link-local prefix is not a default")
	}
	if !IsIPv6LinkLocalRoute(ll) {
		t.Fatal("fe80::/64 must be recognized as link-local")
	}
	if !IsGlobalIPv6(net.ParseIP("2001:db8::10")) {
		t.Fatal("GUA should count as global")
	}
	if IsGlobalIPv6(net.ParseIP("fe80::1")) {
		t.Fatal("link-local is not global")
	}
	if !Gateway6Equal(net.ParseIP("fe80::1"), net.ParseIP("fe80::1")) {
		t.Fatal("link-local gateways should compare equal")
	}
}
