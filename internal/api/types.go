package api

import "time"

type InterfaceStatus struct {
	Name       string  `json:"name"`
	Role       string  `json:"role"`
	State      string  `json:"state"`
	LossPct    float64 `json:"loss_pct"`
	AvgLatency string  `json:"avg_latency"`
	P95Latency string  `json:"p95_latency"`
	LinkUp     bool    `json:"link_up"`
	HasIP      bool    `json:"has_ip"`
	HasGateway bool    `json:"has_gateway"`
	Address    string  `json:"address,omitempty"`
	Gateway    string  `json:"gateway,omitempty"`
}

type LastSwitch struct {
	Time   time.Time `json:"time"`
	From   string    `json:"from"`
	To     string    `json:"to"`
	Reason string    `json:"reason"`
	Mode   string    `json:"mode"`
}

type Status struct {
	Mode       string            `json:"mode"`
	Active     string            `json:"active"`
	ActiveRole string            `json:"active_role"`
	Uptime     string            `json:"uptime"`
	UptimeSec  float64           `json:"uptime_seconds"`
	LastSwitch *LastSwitch       `json:"last_switch,omitempty"`
	Interfaces []InterfaceStatus `json:"interfaces"`
}

type SwitchRequest struct {
	Target string `json:"target"`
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
	History(limit int) any
}
