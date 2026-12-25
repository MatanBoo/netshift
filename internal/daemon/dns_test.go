package daemon

import (
	"io"
	"log/slog"
	"testing"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
)

func TestDaemonDNSModeAndFlush(t *testing.T) {
	cfg := testConfig()
	cfg.DNS.Mode = "auto"
	checker := &fakeChecker{links: map[string]probe.LinkStatus{}}
	prober := &fakeProber{success: map[string]bool{}}
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), checker, prober, &route.Memory{})
	isolateVPN(d)

	st := d.DNS()
	if st.Mode != "auto" {
		t.Fatalf("mode=%s", st.Mode)
	}
	if err := d.UpdateDNS(api.DNSRequest{Mode: "protect"}); err == nil {
		t.Fatal("expected invalid mode to fail")
	}
	if err := d.UpdateDNS(api.DNSRequest{Mode: "off"}); err != nil {
		t.Fatal(err)
	}
	if d.DNS().Mode != "off" {
		t.Fatalf("mode=%s", d.DNS().Mode)
	}
	if err := d.UpdateDNS(api.DNSRequest{Action: "flush"}); err != nil {
		t.Fatal(err)
	}
	if err := d.UpdateDNS(api.DNSRequest{Action: "wipe"}); err == nil {
		t.Fatal("expected invalid action to fail")
	}
}
