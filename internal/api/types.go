package api

import (
	"strings"
	"time"
)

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
	Priority         int           `json:"priority,omitempty"`
	Metric           int           `json:"metric,omitempty"`
	DNS              []string      `json:"dns,omitempty"`
	Manager          string        `json:"manager,omitempty"`
	IPv6Address      string        `json:"ipv6_address,omitempty"`
	IPv6Gateway      string        `json:"ipv6_gateway,omitempty"`
	IPv6Default      bool          `json:"ipv6_default,omitempty"`
	IPv6Suppressed   bool          `json:"ipv6_suppressed,omitempty"`
}

type LastSwitch struct {
	Time   time.Time `json:"time"`
	From   string    `json:"from"`
	To     string    `json:"to"`
	Reason string    `json:"reason"`
	Mode   string    `json:"mode"`
}

type Status struct {
	Mode                string               `json:"mode"`
	Active              string               `json:"active"`
	ActiveRole          string               `json:"active_role"`
	Uptime              string               `json:"uptime"`
	UptimeSec           float64              `json:"uptime_seconds"`
	LastSwitch          *LastSwitch          `json:"last_switch,omitempty"`
	Interfaces          []InterfaceStatus    `json:"interfaces"`
	WebListen           string               `json:"web_listen,omitempty"`
	WebAuth             bool                 `json:"web_auth,omitempty"`
	AutoDHCP            bool                 `json:"auto_dhcp"`
	BackupInterface     string               `json:"backup_interface,omitempty"`
	DesktopProfile      bool                 `json:"desktop_profile,omitempty"`
	UsableConnections   int                  `json:"usable_connections,omitempty"`
	MonitorOnly         bool                 `json:"monitor_only,omitempty"`
	RouteNote           string               `json:"route_note,omitempty"`
	EcoStandby          bool                 `json:"eco_standby"`
	CellularSaver       CellularSaverStatus  `json:"cellular_saver"`
	BackupProbeInterval string               `json:"backup_probe_interval,omitempty"`
	Usage               UsageStatus          `json:"usage"`
	DataCap             DataCapStatus        `json:"data_cap"`
	Thresholds          ThresholdsStatus     `json:"thresholds"`
	FailoverTest        FailoverTestStatus   `json:"failover_test"`
	Auth                AuthStatus           `json:"auth"`
	Hooks               HooksStatus          `json:"hooks"`
	DNS                 DNSStatus            `json:"dns"`
	Speedtest           SpeedtestResponse    `json:"speedtest"`
	Integrations        IntegrationsStatus   `json:"integrations"`
	Profile             ProfileStatus        `json:"profile"`
	NetworkManager      NetworkManagerStatus `json:"network_manager"`
	LoadBalance         LoadBalanceStatus    `json:"load_balance"`
	VPN                 VPNStatus            `json:"vpn"`
	Conntrack           ConntrackStatus      `json:"conntrack"`
	IPv6                IPv6Status           `json:"ipv6"`
	RPFilter            RPFilterStatus       `json:"rp_filter"`
	Recovery            RecoveryStatus       `json:"recovery"`
	WebLanguage         string               `json:"web_language,omitempty"`
	TrustUSBTether      bool                 `json:"trust_usb_tether"`
	ConfigApply         ConfigApplyStatus    `json:"config_apply"`
}

// RecoveryLinkStatus is live auto-recovery state for one interface.
type RecoveryLinkStatus struct {
	Name                string     `json:"name"`
	State               string     `json:"state"`
	Reason              string     `json:"reason,omitempty"`
	USB                 bool       `json:"usb,omitempty"`
	ConsecutiveAttempts int        `json:"consecutive_attempts"`
	LastAttemptAt       *time.Time `json:"last_attempt_at,omitempty"`
	LastStep            string     `json:"last_step,omitempty"`
	LastResult          string     `json:"last_result,omitempty"`
	NextEligibleAt      *time.Time `json:"next_eligible_at,omitempty"`
	StalledSince        *time.Time `json:"stalled_since,omitempty"`
	Paused              bool       `json:"paused"`
}

// RecoveryEvent is one recovery attempt or skip.
type RecoveryEvent struct {
	Time    time.Time `json:"time"`
	Iface   string    `json:"iface"`
	Step    string    `json:"step,omitempty"`
	Attempt int       `json:"attempt,omitempty"`
	Result  string    `json:"result"`
	Reason  string    `json:"reason,omitempty"`
	Manual  bool      `json:"manual,omitempty"`
}

// RecoveryStatus is the live USB / modem auto-recovery policy and state.
type RecoveryStatus struct {
	Enabled      bool                 `json:"enabled"`
	After        string               `json:"after"`
	Cooldown     string               `json:"cooldown"`
	MaxAttempts  int                  `json:"max_attempts"`
	Scope        string               `json:"scope"`
	Interfaces   []string             `json:"interfaces,omitempty"`
	HookCommand  string               `json:"hook_command,omitempty"`
	HookTimeout  string               `json:"hook_timeout,omitempty"`
	BackoffCap   string               `json:"backoff_cap,omitempty"`
	IntentWindow string               `json:"intent_window,omitempty"`
	Links        []RecoveryLinkStatus `json:"links"`
	Events       []RecoveryEvent      `json:"events"`
}

// RecoveryRequest updates auto-recovery settings and optionally triggers one iface.
type RecoveryRequest struct {
	Enabled     *bool     `json:"enabled"`
	After       *string   `json:"after"`
	Cooldown    *string   `json:"cooldown"`
	MaxAttempts *int      `json:"max_attempts"`
	Scope       *string   `json:"scope"`
	Interfaces  *[]string `json:"interfaces"`
	HookCommand *string   `json:"hook_command"`
	Trigger     string    `json:"trigger,omitempty"`
}

// HasUpdate reports whether the request changes at least one recovery field.
func (r RecoveryRequest) HasUpdate() bool {
	return r.Enabled != nil || r.After != nil || r.Cooldown != nil || r.MaxAttempts != nil || r.Scope != nil || r.Interfaces != nil || r.HookCommand != nil || strings.TrimSpace(r.Trigger) != ""
}

// RPFilterInterface is one managed WAN reverse-path filter value.
type RPFilterInterface struct {
	Name      string `json:"name"`
	Value     int    `json:"value"`
	Effective int    `json:"effective"`
	Adjusted  bool   `json:"adjusted"`
}

// RPFilterStatus is live Linux reverse-path filtering state.
type RPFilterStatus struct {
	Mode       string              `json:"mode"`
	All        int                 `json:"all"`
	Interfaces []RPFilterInterface `json:"interfaces"`
	Healthy    bool                `json:"healthy"`
	LastError  string              `json:"last_error,omitempty"`
}

// RPFilterRequest updates rp_filter.mode.
type RPFilterRequest struct {
	Mode string `json:"mode"`
}

// DoctorCheck is one diagnostic result.
type DoctorCheck struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
	Hint   string `json:"hint,omitempty"`
}

// DoctorReport is the structured netshift doctor output.
type DoctorReport struct {
	OK     bool          `json:"ok"`
	Passed int           `json:"passed"`
	Warned int           `json:"warned"`
	Failed int           `json:"failed"`
	Checks []DoctorCheck `json:"checks"`
}

// IPv6InterfaceStatus is per-WAN IPv6 default-route state.
type IPv6InterfaceStatus struct {
	Name          string `json:"name"`
	Address       string `json:"address,omitempty"`
	Gateway       string `json:"gateway,omitempty"`
	DefaultActive bool   `json:"default_active"`
	Suppressed    bool   `json:"suppressed"`
	Metric        int    `json:"metric,omitempty"`
}

// IPv6Status is live dual-stack failover state.
type IPv6Status struct {
	Mode       string                `json:"mode"`
	Available  bool                  `json:"available"`
	Interfaces []IPv6InterfaceStatus `json:"interfaces"`
}

// IPv6Request updates ipv6.mode.
type IPv6Request struct {
	Mode string `json:"mode"`
}

// ConntrackStatus is live Docker / NAT conntrack compatibility state.
type ConntrackStatus struct {
	Mode             string     `json:"mode"`
	Available        bool       `json:"available"`
	DetectedBridges  []string   `json:"detected_bridges"`
	LastFlushAt      *time.Time `json:"last_flush_at,omitempty"`
	LastFlushIP      string     `json:"last_flush_ip,omitempty"`
	LastFlushedCount int        `json:"last_flushed_count"`
	LastError        string     `json:"last_error,omitempty"`
}

// ConntrackRequest updates conntrack.mode and optionally flushes stale NAT entries.
type ConntrackRequest struct {
	Mode   string `json:"mode"`
	Action string `json:"action,omitempty"`
}

// VPNInterface is one detected tunnel.
type VPNInterface struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Path string `json:"path"`
	Up   bool   `json:"up"`
}

// VPNEndpoint is a /32 VPN server route pinned to a physical WAN.
type VPNEndpoint struct {
	Dest     string `json:"dest"`
	Iface    string `json:"iface"`
	Gateway  string `json:"gateway,omitempty"`
	Migrated bool   `json:"migrated,omitempty"`
}

// VPNStatus is live VPN coexistence and protection state.
type VPNStatus struct {
	Mode         string         `json:"mode"`
	Protection   string         `json:"protection"`
	FullTunnel   bool           `json:"full_tunnel"`
	OverlayOnly  bool           `json:"overlay_only"`
	SplitDefault bool           `json:"split_default"`
	PauseECMP    bool           `json:"pause_ecmp"`
	Reason       string         `json:"reason,omitempty"`
	Interfaces   []VPNInterface `json:"interfaces"`
	Endpoints    []VPNEndpoint  `json:"endpoints"`
}

// VPNRequest updates vpn.mode.
type VPNRequest struct {
	Mode string `json:"mode"`
}

// WebLanguageOption is one supported dashboard language.
type WebLanguageOption struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Dir  string `json:"dir"`
}

// WebLanguageStatus is the default dashboard language and the supported list.
type WebLanguageStatus struct {
	Language  string              `json:"language"`
	Languages []WebLanguageOption `json:"languages"`
}

// WebLanguageRequest sets the default Web UI language. Empty or "auto" clears it.
type WebLanguageRequest struct {
	Language string `json:"language"`
}

// LoadBalanceLink is one eligible WAN in the current pool.
type LoadBalanceLink struct {
	Name   string `json:"name"`
	Weight int    `json:"weight"`
}

// LoadBalanceExclusion explains why a WAN is kept out of the pool.
type LoadBalanceExclusion struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// LoadBalanceHop is one active multipath nexthop.
type LoadBalanceHop struct {
	Iface   string `json:"iface"`
	Gateway string `json:"gateway,omitempty"`
	Weight  int    `json:"weight"`
}

// LoadBalanceStatus is the live local ECMP / Smart Overflow state.
type LoadBalanceStatus struct {
	Mode              string                 `json:"mode"`
	AllowMetered      bool                   `json:"allow_metered"`
	OverflowMbps      float64                `json:"overflow_mbps"`
	OverflowLatencyMs float64                `json:"overflow_latency_ms"`
	CooldownSec       int                    `json:"cooldown_sec"`
	Weights           map[string]int         `json:"weights"`
	Splitting         bool                   `json:"splitting"`
	OverflowActive    bool                   `json:"overflow_active"`
	OverflowReason    string                 `json:"overflow_reason,omitempty"`
	Eligible          []LoadBalanceLink      `json:"eligible"`
	Excluded          []LoadBalanceExclusion `json:"excluded"`
	Hops              []LoadBalanceHop       `json:"hops"`
	PrimaryMbps       float64                `json:"primary_mbps"`
	PrimaryLatencyMs  float64                `json:"primary_latency_ms"`
}

// LoadBalanceRequest updates the live load-balancing policy.
type LoadBalanceRequest struct {
	Mode              *string         `json:"mode"`
	AllowMetered      *bool           `json:"allow_metered"`
	OverflowMbps      *float64        `json:"overflow_mbps"`
	OverflowLatencyMs *float64        `json:"overflow_latency_ms"`
	CooldownSec       *int            `json:"cooldown_sec"`
	Weights           *map[string]int `json:"weights"`
}

// HasUpdate reports whether the request changes at least one load-balance field.
func (r LoadBalanceRequest) HasUpdate() bool {
	return r.Mode != nil || r.AllowMetered != nil || r.OverflowMbps != nil || r.OverflowLatencyMs != nil || r.CooldownSec != nil || r.Weights != nil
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
	LatencyThresholdMs  float64         `json:"latency_threshold_ms"`
	PacketLossThreshold float64         `json:"packet_loss_threshold"`
	ProbeInterval       string          `json:"probe_interval"`
	Cooldown            string          `json:"cooldown"`
	RecoveryWindow      string          `json:"recovery_window"`
	Profile             string          `json:"profile,omitempty"`
	Presets             []ProfilePreset `json:"presets,omitempty"`
}

// ProfilePreset is one built-in failover policy.
type ProfilePreset struct {
	Name                string  `json:"name"`
	LatencyThresholdMs  float64 `json:"latency_threshold_ms"`
	PacketLossThreshold float64 `json:"packet_loss_threshold"`
	ProbeInterval       string  `json:"probe_interval"`
	Cooldown            string  `json:"cooldown"`
	RecoveryWindow      string  `json:"recovery_window"`
}

// ProfileStatus is the live profile plus available presets.
type ProfileStatus struct {
	Current string          `json:"current"`
	Presets []ProfilePreset `json:"presets"`
}

// ProfileRequest switches the live failover profile.
type ProfileRequest struct {
	Profile string `json:"profile"`
}

// NetworkManagerInterface is per-WAN manager ownership.
type NetworkManagerInterface struct {
	Name    string `json:"name"`
	Manager string `json:"manager"`
}

// NetworkManagerStatus is Linux network-manager coexistence state.
// Detected remains NetworkManager-specific for backward compatibility.
type NetworkManagerStatus struct {
	Detected         bool                      `json:"detected"`
	Mode             string                    `json:"mode"`
	Active           bool                      `json:"active"`
	Reconciliations  uint64                    `json:"reconciliations"`
	LastReconcileAt  *time.Time                `json:"last_reconcile_at,omitempty"`
	DetectedManagers []string                  `json:"detected_managers,omitempty"`
	NetplanRenderer  string                    `json:"netplan_renderer,omitempty"`
	Interfaces       []NetworkManagerInterface `json:"interfaces,omitempty"`
}

// NetworkManagerRequest updates the NetworkManager harmony mode.
type NetworkManagerRequest struct {
	Mode string `json:"mode"`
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
	SetProfile(name string) error
	SetNetworkManagerMode(mode string) error
	UpdateLoadBalance(LoadBalanceRequest) error
	SetVPNMode(mode string) error
	DNS() DNSStatus
	UpdateDNS(DNSRequest) error
	Conntrack() ConntrackStatus
	UpdateConntrack(ConntrackRequest) error
	IPv6() IPv6Status
	UpdateIPv6(IPv6Request) error
	RPFilter() RPFilterStatus
	UpdateRPFilter(RPFilterRequest) error
	Recovery() RecoveryStatus
	UpdateRecovery(RecoveryRequest) error
	Doctor() DoctorReport
}

// ReliabilityController is implemented by the daemon and demo UI for safe
// config apply, rollback, and redacted support bundles.
type ReliabilityController interface {
	ConfigDocument() (ConfigDocument, error)
	ValidateConfigYAML(yamlText string) error
	ApplyConfig(req ConfigApplyRequest) (ConfigApplyStatus, error)
	ConfirmConfig() (ConfigApplyStatus, error)
	RollbackConfig() (ConfigApplyStatus, error)
	ConfigApplyStatus() ConfigApplyStatus
	SupportBundle() (filename string, payload []byte, err error)
}

// ConfigDocument is the live on-disk configuration.
type ConfigDocument struct {
	Path string `json:"path"`
	YAML string `json:"yaml"`
}

// ConfigApplyRequest starts a safe or immediate config apply.
type ConfigApplyRequest struct {
	YAML    string `json:"yaml"`
	Path    string `json:"path,omitempty"`
	Confirm bool   `json:"confirm"`
	Timeout string `json:"timeout,omitempty"`
}

// ConfigApplyStatus reports whether a rollback window is active.
type ConfigApplyStatus struct {
	Pending          bool    `json:"pending"`
	RemainingSeconds float64 `json:"remaining_seconds"`
	TimeoutSeconds   int     `json:"timeout_seconds,omitempty"`
	Deadline         string  `json:"deadline,omitempty"`
	ConfigPath       string  `json:"config_path,omitempty"`
}

// Wave2Controller is implemented by the daemon and demo UI for v0.3 features.
type Wave2Controller interface {
	Interfaces() InterfacesResponse
	ReorderInterfaces([]string) error
	Hooks() HooksStatus
	UpdateHooks(HooksRequest) error
	TestHook(event string) (HookResult, error)
	StartSpeedtest(iface string) (SpeedtestResult, error)
	SpeedtestResults() SpeedtestResponse
	PrometheusText() string
	PrometheusEnabled() bool
	HomeAssistant() HomeAssistantStatus
	Integrations() IntegrationsStatus
}

type InterfacePriority struct {
	Name     string  `json:"name"`
	Priority int     `json:"priority"`
	Role     string  `json:"role"`
	State    string  `json:"state"`
	Metric   int     `json:"metric"`
	Latency  string  `json:"latency,omitempty"`
	LossPct  float64 `json:"loss_pct"`
	Active   bool    `json:"active"`
}

type InterfacesResponse struct {
	Active     string              `json:"active"`
	Mode       string              `json:"mode"`
	Chain      []string            `json:"chain,omitempty"`
	Interfaces []InterfacePriority `json:"interfaces"`
}

type ReorderRequest struct {
	Interfaces []string `json:"interfaces"`
}

type HooksStatus struct {
	Enabled    bool        `json:"enabled"`
	OnFailover string      `json:"on_failover"`
	OnFailback string      `json:"on_failback"`
	OnDegraded string      `json:"on_degraded"`
	OnSwitch   string      `json:"on_switch,omitempty"`
	Timeout    string      `json:"timeout"`
	Last       *HookResult `json:"last,omitempty"`
}

type HooksRequest struct {
	Enabled    *bool   `json:"enabled"`
	OnFailover *string `json:"on_failover"`
	OnFailback *string `json:"on_failback"`
	OnDegraded *string `json:"on_degraded"`
	Timeout    *string `json:"timeout"`
	Test       string  `json:"test,omitempty"`
}

type HookResult struct {
	Event      string `json:"event"`
	Command    string `json:"command,omitempty"`
	ExitCode   int    `json:"exit_code"`
	DurationMs int64  `json:"duration_ms"`
	Output     string `json:"output,omitempty"`
	Error      string `json:"error,omitempty"`
	TimedOut   bool   `json:"timed_out,omitempty"`
}

// DNSStatus is live Linux DNS failover compatibility state.
type DNSStatus struct {
	Mode            string    `json:"mode"`
	Backend         string    `json:"backend"`
	ActiveInterface string    `json:"active_interface,omitempty"`
	Servers         []string  `json:"servers"`
	Healthy         bool      `json:"healthy"`
	FallbackActive  bool      `json:"fallback_active"`
	LastSyncAt      time.Time `json:"last_sync_at,omitempty"`
	LastError       string    `json:"last_error,omitempty"`
}

// DNSRequest updates dns.mode and optionally flushes the resolver.
type DNSRequest struct {
	Mode   string `json:"mode"`
	Action string `json:"action,omitempty"`
}

type SpeedtestRequest struct {
	Interface string `json:"interface"`
}

type SpeedtestResult struct {
	Interface     string    `json:"interface"`
	DownloadMbps  float64   `json:"download_mbps"`
	UploadMbps    float64   `json:"upload_mbps"`
	PingMs        float64   `json:"ping_ms"`
	DownloadBytes int64     `json:"download_bytes"`
	UploadBytes   int64     `json:"upload_bytes"`
	DurationMs    int64     `json:"duration_ms"`
	StartedAt     time.Time `json:"started_at,omitempty"`
	FinishedAt    time.Time `json:"finished_at,omitempty"`
	Running       bool      `json:"running,omitempty"`
	Error         string    `json:"error,omitempty"`
	Warning       string    `json:"warning,omitempty"`
}

type SpeedtestResponse struct {
	Running bool                       `json:"running"`
	Results map[string]SpeedtestResult `json:"results"`
}

type HomeAssistantInterface struct {
	Name      string  `json:"name"`
	Role      string  `json:"role"`
	Priority  int     `json:"priority"`
	State     string  `json:"state"`
	LatencyMs float64 `json:"latency_ms"`
	LossPct   float64 `json:"loss_pct"`
	Active    bool    `json:"active"`
	RXBytes   uint64  `json:"rx_bytes"`
	TXBytes   uint64  `json:"tx_bytes"`
}

type HomeAssistantStatus struct {
	Active             string                   `json:"active"`
	Mode               string                   `json:"mode"`
	ActiveRole         string                   `json:"active_role"`
	CellularSaver      bool                     `json:"cellular_saver"`
	DataCapEnabled     bool                     `json:"data_cap_enabled"`
	DataCapReached     bool                     `json:"data_cap_reached"`
	DataCapUsedPercent float64                  `json:"data_cap_used_percent"`
	LastFailover       string                   `json:"last_failover,omitempty"`
	LastFailoverFrom   string                   `json:"last_failover_from,omitempty"`
	LastFailoverTo     string                   `json:"last_failover_to,omitempty"`
	LastFailoverReason string                   `json:"last_failover_reason,omitempty"`
	UptimeSeconds      float64                  `json:"uptime_seconds"`
	Interfaces         []HomeAssistantInterface `json:"interfaces"`
}

type IntegrationsStatus struct {
	PrometheusEnabled bool   `json:"prometheus_enabled"`
	PrometheusURL     string `json:"prometheus_url"`
	HomeAssistantURL  string `json:"homeassistant_url"`
	HomeAssistantYAML string `json:"homeassistant_yaml,omitempty"`
}
