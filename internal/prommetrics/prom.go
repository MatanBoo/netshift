package prommetrics

import (
	"strconv"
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
	b.Grow(512 + len(s.Interfaces)*384)
	writeGauge(&b, "netshift_up", "1 if the netshift daemon is running", float64(bool01(s.Up)))
	writeCounter(&b, "netshift_failover_total", "Total automatic and manual WAN switches", float64(s.FailoverTotal))
	writeGauge(&b, "netshift_cellular_saver_enabled", "1 if Cellular Saver is enabled", float64(bool01(s.SaverEnabled)))
	writeGauge(&b, "netshift_data_cap_used_bytes", "Cellular data-cap bytes used", float64(s.CapUsed))
	writeGauge(&b, "netshift_data_cap_limit_bytes", "Cellular data-cap limit in bytes", float64(s.CapLimit))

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
		writeIfaceGauge(&b, "netshift_interface_up", iface.Name, float64(bool01(iface.Up)))
		writeIfaceGauge(&b, "netshift_interface_active", iface.Name, float64(bool01(iface.Active)))
		writeIfaceGauge(&b, "netshift_interface_latency_ms", iface.Name, iface.LatencyMs)
		writeIfaceGauge(&b, "netshift_interface_packet_loss_percent", iface.Name, iface.LossPct)
		writeIfaceCounter(&b, "netshift_interface_rx_bytes_total", iface.Name, iface.RXBytes)
		writeIfaceCounter(&b, "netshift_interface_tx_bytes_total", iface.Name, iface.TXBytes)
	}
	return b.String()
}

func writeGauge(b *strings.Builder, name, help string, value float64) {
	b.WriteString("# HELP ")
	b.WriteString(name)
	b.WriteByte(' ')
	b.WriteString(help)
	b.WriteString("\n# TYPE ")
	b.WriteString(name)
	b.WriteString(" gauge\n")
	b.WriteString(name)
	b.WriteByte(' ')
	b.WriteString(strconv.FormatFloat(value, 'g', -1, 64))
	b.WriteByte('\n')
}

func writeCounter(b *strings.Builder, name, help string, value float64) {
	b.WriteString("# HELP ")
	b.WriteString(name)
	b.WriteByte(' ')
	b.WriteString(help)
	b.WriteString("\n# TYPE ")
	b.WriteString(name)
	b.WriteString(" counter\n")
	b.WriteString(name)
	b.WriteByte(' ')
	b.WriteString(strconv.FormatFloat(value, 'g', -1, 64))
	b.WriteByte('\n')
}

func writeIfaceGauge(b *strings.Builder, name, iface string, value float64) {
	b.WriteString(name)
	b.WriteString(`{interface=`)
	b.WriteString(strconv.Quote(iface))
	b.WriteString("} ")
	b.WriteString(strconv.FormatFloat(value, 'g', -1, 64))
	b.WriteByte('\n')
}

func writeIfaceCounter(b *strings.Builder, name, iface string, value uint64) {
	b.WriteString(name)
	b.WriteString(`{interface=`)
	b.WriteString(strconv.Quote(iface))
	b.WriteString("} ")
	b.WriteString(strconv.FormatUint(value, 10))
	b.WriteByte('\n')
}

func bool01(v bool) int {
	if v {
		return 1
	}
	return 0
}
