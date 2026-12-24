package prommetrics

import (
	"strings"
	"testing"
)

func TestRenderContainsRequiredMetrics(t *testing.T) {
	text := Render(Snapshot{
		Up: true, FailoverTotal: 3, SaverEnabled: true, CapUsed: 10, CapLimit: 100,
		Interfaces: []Sample{{Name: "eth0", Up: true, Active: true, LatencyMs: 12.5, LossPct: 0, RXBytes: 9, TXBytes: 4}},
	})
	for _, name := range []string{
		"netshift_up",
		"netshift_interface_up",
		"netshift_interface_active",
		"netshift_interface_latency_ms",
		"netshift_interface_packet_loss_percent",
		"netshift_interface_rx_bytes_total",
		"netshift_interface_tx_bytes_total",
		"netshift_failover_total",
		"netshift_cellular_saver_enabled",
		"netshift_data_cap_used_bytes",
		"netshift_data_cap_limit_bytes",
	} {
		if !strings.Contains(text, name) {
			t.Fatalf("missing %s in:\n%s", name, text)
		}
	}
}
