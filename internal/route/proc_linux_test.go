//go:build linux

package route

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProcGatewayReadsDHCPMetric600(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "route")
	// 10.211.21.167 is A715D30A in /proc/net/route little-endian hex.
	body := "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT\n" +
		"wlp3s0\t00000000\tA715D30A\t0003\t0\t0\t600\t00000000\t0\t0\t0\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := ProcRoutePath
	ProcRoutePath = path
	t.Cleanup(func() { ProcRoutePath = prev })

	gw := ProcGateway("wlp3s0")
	if gw == nil || gw.String() != "10.211.21.167" {
		t.Fatalf("gateway=%v", gw)
	}
	if !ProcHasDefault() {
		t.Fatal("dhcp default route should count as a usable WAN route")
	}
	if ProcGateway("enp2s0") != nil {
		t.Fatal("down ethernet must not inherit the wifi gateway")
	}
}
