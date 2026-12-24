package prommetrics

import (
	"fmt"
	"strings"
)

// Sample is one interface snapshot used to render Prometheus text.
type Sample struct {
	Name      string
	Up        bool
	Active    bool
	LatencyMs float64
	LossPct   float64
	RXBytes   uint64
	TXBytes   uint64
	Saver     bool
	CapUsed   uint64
	CapLimit  uint64
}

// Snapshot is the daemon view exported at /metrics.
type Snapshot struct {
	Up            bool
	FailoverTotal uint64
	SaverEnabled  bool
	CapUsed       uint64
	CapLimit      uint64
	Interfaces    []Sample
}

// Render writes Prometheus text exposition format.
func Render(s Snapshot) string {
	var b strings.Builder
	writeGauge(&b, "netshift_up", "1 if the netshift daemon is running", float64(bool01(s.Up)), nil)
	writeCounter(&b, "netshift_failover_total", "Total automatic and manual WAN switches", float64(s.FailoverTotal), nil)
	writeGauge(&b, "netshift_cellular_saver_enabled", "1 if Cellular Saver is enabled", float64(bool01(s.SaverEnabled)), nil)
	writeGauge(&b, "netshift_data_cap_used_bytes", "Cellular data-cap bytes used", float64(s.CapUsed), nil)
	writeGauge(&b, "netshift_data_cap_limit_bytes", "Cellular data-cap limit in bytes", float64(s.CapLimit), nil)

	b.WriteString("# HELP netshift_interface_up 1 if the WAN link is up with address and gateway\n")
	b.WriteString("# TYPE netshift_interface_up gauge\n")
	b.WriteString("# HELP netshift_interface_active 1 if this WAN currently carries the default route\n")
	b.WriteString("# TYPE netshift_interface_active gauge\n")
	b.WriteString("# HELP netshift_interface_latency_ms Current probe latency in milliseconds\n")
	b.WriteString("# TYPE netshift_interface_latency_ms gauge\n")
	b.WriteString("# HELP netshift_interface_packet_loss_percent Rolling packet loss percent\n")
	b.WriteString("# TYPE netshift_interface_packet_loss_percent gauge\n")
	b.WriteString("# HELP netshift_interface_rx_bytes_total Accumulated RX bytes since usage reset\n")
	b.WriteString("# TYPE netshift_interface_rx_bytes_total counter\n")
	b.WriteString("# HELP netshift_interface_tx_bytes_total Accumulated TX bytes since usage reset\n")
	b.WriteString("# TYPE netshift_interface_tx_bytes_total counter\n")

	for _, iface := range s.Interfaces {
		labels := fmt.Sprintf(`interface=%q`, iface.Name)
		fmt.Fprintf(&b, "netshift_interface_up{%s} %d\n", labels, bool01(iface.Up))
		fmt.Fprintf(&b, "netshift_interface_active{%s} %d\n", labels, bool01(iface.Active))
		fmt.Fprintf(&b, "netshift_interface_latency_ms{%s} %g\n", labels, iface.LatencyMs)
		fmt.Fprintf(&b, "netshift_interface_packet_loss_percent{%s} %g\n", labels, iface.LossPct)
		fmt.Fprintf(&b, "netshift_interface_rx_bytes_total{%s} %d\n", labels, iface.RXBytes)
		fmt.Fprintf(&b, "netshift_interface_tx_bytes_total{%s} %d\n", labels, iface.TXBytes)
	}
	return b.String()
}

func writeGauge(b *strings.Builder, name, help string, value float64, labels map[string]string) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s gauge\n%s %g\n", name, help, name, metric(name, labels), value)
}

func writeCounter(b *strings.Builder, name, help string, value float64, labels map[string]string) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s counter\n%s %g\n", name, help, name, metric(name, labels), value)
}

func metric(name string, labels map[string]string) string {
	if len(labels) == 0 {
		return name
	}
	parts := make([]string, 0, len(labels))
	for k, v := range labels {
		parts = append(parts, fmt.Sprintf(`%s=%q`, k, v))
	}
	return name + "{" + strings.Join(parts, ",") + "}"
}

func bool01(v bool) int {
	if v {
		return 1
	}
	return 0
}
