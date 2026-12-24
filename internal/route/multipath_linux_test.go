//go:build linux

package route

import (
	"net"
	"testing"
)

func TestBuildMultipathNexthopsWeights(t *testing.T) {
	hops := BuildMultipathNexthops(map[string]int{"eth0": 2, "wlan0": 3}, []Hop{
		{Iface: "eth0", Gateway: net.ParseIP("192.168.1.1"), Weight: 1},
		{Iface: "wlan0", Gateway: net.ParseIP("192.168.2.1"), Weight: 4},
	})
	if len(hops) != 2 {
		t.Fatalf("nexthops=%d", len(hops))
	}
	if hops[0].LinkIndex != 2 || hops[0].Hops != 0 {
		t.Fatalf("eth0 hop=%+v", hops[0])
	}
	if hops[1].LinkIndex != 3 || hops[1].Hops != 3 {
		t.Fatalf("wlan0 hop=%+v", hops[1])
	}
	if hops[0].Gw.String() != "192.168.1.1" {
		t.Fatalf("gw=%v", hops[0].Gw)
	}
}
