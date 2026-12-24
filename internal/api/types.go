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
}
