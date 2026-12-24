package api

import "time"

// ProbeSample is one recent probe round exposed for live charts.
type ProbeSample struct {
	Time      time.Time `json:"time"`
	Success   bool      `json:"success"`
	LatencyMs float64   `json:"latency_ms"`
}

type InterfaceStatus struct {
	Name             string        `json:"name"`
	Role             string        `json:"role"`
	State            string        `json:"state"`
	LossPct          float64       `json:"loss_pct"`
	AvgLatency       string        `json:"avg_latency"`
	P95Latency       string        `json:"p95_latency"`
	CurrentLatency   string        `json:"current_latency,omitempty"`
	CurrentLatencyMs float64       `json:"current_latency_ms"`
	LinkUp           bool          `json:"link_up"`
	HasIP            bool          `json:"has_ip"`
	HasGateway       bool          `json:"has_gateway"`
	Address          string        `json:"address,omitempty"`
	Gateway          string        `json:"gateway,omitempty"`
	Samples          []ProbeSample `json:"samples,omitempty"`
	RXBytes          uint64        `json:"rx_bytes"`
	TXBytes          uint64        `json:"tx_bytes"`
	TotalBytes       uint64        `json:"total_bytes"`
	Cellular         bool          `json:"cellular,omitempty"`
}

type LastSwitch struct {
	Time   time.Time `json:"time"`
	From   string    `json:"from"`
	To     string    `json:"to"`
	Reason string    `json:"reason"`
	Mode   string    `json:"mode"`
}

type Status struct {
	Mode                string              `json:"mode"`
	Active              string              `json:"active"`
	ActiveRole          string              `json:"active_role"`
	Uptime              string              `json:"uptime"`
	UptimeSec           float64             `json:"uptime_seconds"`
	LastSwitch          *LastSwitch         `json:"last_switch,omitempty"`
	Interfaces          []InterfaceStatus   `json:"interfaces"`
	WebListen           string              `json:"web_listen,omitempty"`
	WebAuth             bool                `json:"web_auth,omitempty"`
	AutoDHCP            bool                `json:"auto_dhcp"`
	BackupInterface     string              `json:"backup_interface,omitempty"`
	EcoStandby          bool                `json:"eco_standby"`
	CellularSaver       CellularSaverStatus `json:"cellular_saver"`
	BackupProbeInterval string              `json:"backup_probe_interval,omitempty"`
	Usage               UsageStatus         `json:"usage"`
	DataCap             DataCapStatus       `json:"data_cap"`
	Thresholds          ThresholdsStatus    `json:"thresholds"`
	FailoverTest        FailoverTestStatus  `json:"failover_test"`
	Auth                AuthStatus          `json:"auth"`
}

// UsageStatus is cumulative traffic since the last reset.
type UsageStatus struct {
	ResetAt time.Time `json:"reset_at"`
}

// DataCapStatus is the live cellular data-cap policy.
type DataCapStatus struct {
	Enabled     bool     `json:"enabled"`
	LimitValue  float64  `json:"limit_value"`
	LimitUnit   string   `json:"limit_unit"`
	LimitBytes  uint64   `json:"limit_bytes"`
	Interfaces  []string `json:"interfaces"`
	Action      string   `json:"action"`
	Reached     bool     `json:"reached"`
	Override    bool     `json:"override"`
	UsedBytes   uint64   `json:"used_bytes"`
	UsedPercent float64  `json:"used_percent"`
}

// ThresholdsStatus is the live failover / probe policy.
type ThresholdsStatus struct {
	LatencyThresholdMs  float64 `json:"latency_threshold_ms"`
	PacketLossThreshold float64 `json:"packet_loss_threshold"`
	ProbeInterval       string  `json:"probe_interval"`
	Cooldown            string  `json:"cooldown"`
	RecoveryWindow      string  `json:"recovery_window"`
}

// FailoverTestStatus reports an in-flight simulated failover.
type FailoverTestStatus struct {
	Running          bool      `json:"running"`
	RemainingSeconds float64   `json:"remaining_seconds,omitempty"`
	Until            time.Time `json:"until,omitempty"`
}

// AuthStatus is the public password-protection state. Hashes are never exposed.
type AuthStatus struct {
	Enabled bool `json:"enabled"`
}

// CellularSaverStatus is the live Cellular Saver policy exposed to the UI.
type CellularSaverStatus struct {
	Enabled         bool     `json:"enabled"`
	Interfaces      []string `json:"interfaces"`
	IntervalSeconds int      `json:"interval_seconds"`
}

type SwitchRequest struct {
	Target string `json:"target"`
}

type AutoDHCPRequest struct {
	Enabled *bool `json:"enabled"`
}

type EcoStandbyRequest struct {
	Enabled         *bool     `json:"enabled"`
	Interfaces      *[]string `json:"interfaces"`
	IntervalSeconds *int      `json:"interval_seconds"`
}

// HasUpdate reports whether the request changes at least one Cellular Saver field.
func (r EcoStandbyRequest) HasUpdate() bool {
	return r.Enabled != nil || r.Interfaces != nil || r.IntervalSeconds != nil
}

type HistoryResponse struct {
	Events any `json:"events"`
}

// DataCapRequest updates the cellular data-cap policy.
type DataCapRequest struct {
	Enabled    *bool     `json:"enabled"`
	LimitValue *float64  `json:"limit_value"`
	LimitUnit  *string   `json:"limit_unit"`
	Interfaces *[]string `json:"interfaces"`
	Action     *string   `json:"action"`
	Override   *bool     `json:"override"`
}

// HasUpdate reports whether the request changes at least one data-cap field.
func (r DataCapRequest) HasUpdate() bool {
	return r.Enabled != nil || r.LimitValue != nil || r.LimitUnit != nil || r.Interfaces != nil || r.Action != nil || r.Override != nil
}

// ThresholdsRequest updates live failover / probe thresholds.
type ThresholdsRequest struct {
	LatencyThresholdMs  *float64 `json:"latency_threshold_ms"`
	PacketLossThreshold *float64 `json:"packet_loss_threshold"`
	ProbeInterval       *string  `json:"probe_interval"`
	Cooldown            *string  `json:"cooldown"`
	RecoveryWindow      *string  `json:"recovery_window"`
}

// HasUpdate reports whether the request changes at least one threshold.
func (r ThresholdsRequest) HasUpdate() bool {
	return r.LatencyThresholdMs != nil || r.PacketLossThreshold != nil || r.ProbeInterval != nil || r.Cooldown != nil || r.RecoveryWindow != nil
}

// FailoverTestRequest starts a timed backup switch that always reverts.
type FailoverTestRequest struct {
	DurationSeconds int `json:"duration_seconds"`
}

// MetricsPoint is one aggregated latency / loss bucket.
type MetricsPoint struct {
	Time         time.Time `json:"time"`
	AvgLatencyMs float64   `json:"avg_latency_ms"`
	LossPct      float64   `json:"loss_pct"`
	Samples      int       `json:"samples"`
}

// MetricsSeries is historical points for one interface.
type MetricsSeries struct {
	Name   string         `json:"name"`
	Role   string         `json:"role,omitempty"`
	Points []MetricsPoint `json:"points"`
}

// MetricsResponse is returned by GET /api/v1/metrics.
type MetricsResponse struct {
	Range      string          `json:"range"`
	Interval   string          `json:"interval"`
	Interfaces []MetricsSeries `json:"interfaces"`
}

// AuthUpdateRequest enables, changes, or disables the Web UI password.
type AuthUpdateRequest struct {
	Action          string `json:"action"`
	Password        string `json:"password"`
	CurrentPassword string `json:"current_password"`
}

// LoginRequest is the in-app login body.
type LoginRequest struct {
	Password string `json:"password"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

// Controller is implemented by the daemon and consumed by HTTP handlers.
type Controller interface {
	Status() Status
	Switch(target string) error
	Auto() error
	SetAutoDHCP(enabled bool) error
	UpdateEcoStandby(EcoStandbyRequest) error
	History(limit int) any
	ResetUsage() error
	Metrics(rangeName string) (MetricsResponse, error)
	TestFailover(duration time.Duration) error
	UpdateDataCap(DataCapRequest) error
	UpdateThresholds(ThresholdsRequest) error
}
