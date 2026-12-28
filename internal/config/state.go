package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RuntimeState is the on-disk overlay written when the Web UI or API changes
// live settings. Pointers distinguish omitted keys from explicit values so a
// partial file can override only the fields it contains.
type RuntimeState struct {
	AutoDHCP       *bool                `json:"auto_dhcp,omitempty"`
	EcoStandby     *bool                `json:"eco_standby,omitempty"`
	CellularSaver  *CellularSaverState  `json:"cellular_saver,omitempty"`
	Notifications  *NotificationsConfig `json:"notifications,omitempty"`
	Usage          *UsageState          `json:"usage,omitempty"`
	DataCap        *DataCapState        `json:"data_cap,omitempty"`
	Thresholds     *ThresholdsState     `json:"thresholds,omitempty"`
	Auth           *AuthState           `json:"auth,omitempty"`
	Interfaces     []InterfaceConfig    `json:"interfaces,omitempty"`
	Hooks          *HooksConfig         `json:"hooks,omitempty"`
	DNS            *DNSState            `json:"dns,omitempty"`
	Profile        *string              `json:"profile,omitempty"`
	NetworkManager *string              `json:"network_manager,omitempty"`
	LoadBalance    *LoadBalanceState    `json:"load_balance,omitempty"`
	VPN            *VPNState            `json:"vpn,omitempty"`
	Conntrack      *ConntrackState      `json:"conntrack,omitempty"`
	IPv6           *IPv6State           `json:"ipv6,omitempty"`
	RPFilter       *RPFilterState       `json:"rp_filter,omitempty"`
	Recovery       *RecoveryState       `json:"recovery,omitempty"`
	WebLanguage    *string              `json:"web_language,omitempty"`
	TrustUSBTether *bool                `json:"trust_usb_tether,omitempty"`
}

// RecoveryState is the persisted USB / modem auto-recovery policy.
type RecoveryState struct {
	Enabled      bool     `json:"enabled"`
	After        string   `json:"after,omitempty"`
	Cooldown     string   `json:"cooldown,omitempty"`
	MaxAttempts  int      `json:"max_attempts,omitempty"`
	Scope        string   `json:"scope,omitempty"`
	Interfaces   []string `json:"interfaces,omitempty"`
	HookCommand  string   `json:"hook_command,omitempty"`
	HookTimeout  string   `json:"hook_timeout,omitempty"`
	BackoffCap   string   `json:"backoff_cap,omitempty"`
	IntentWindow string   `json:"intent_window,omitempty"`
}

// RPFilterState is the persisted reverse-path filtering mode.
type RPFilterState struct {
	Mode string `json:"mode"`
}

// IPv6State is the persisted dual-stack failover mode.
type IPv6State struct {
	Mode string `json:"mode"`
}

// ConntrackState is the persisted NAT conntrack cleanup mode.
type ConntrackState struct {
	Mode string `json:"mode"`
}

// VPNState is the persisted VPN coexistence mode.
type VPNState struct {
	Mode string `json:"mode"`
}

// LoadBalanceState is the persisted local ECMP / Smart Overflow policy.
type LoadBalanceState struct {
	Mode              string         `json:"mode"`
	AllowMetered      bool           `json:"allow_metered"`
	OverflowMbps      float64        `json:"overflow_mbps"`
	OverflowLatencyMs float64        `json:"overflow_latency_ms"`
	CooldownSec       int            `json:"cooldown_sec"`
	Weights           map[string]int `json:"weights,omitempty"`
}

// DNSState is the persisted DNS compatibility policy.
type DNSState struct {
	Mode            string              `json:"mode,omitempty"`
	FallbackServers []string            `json:"fallback_servers,omitempty"`
	Enabled         *bool               `json:"enabled,omitempty"`
	Interfaces      map[string][]string `json:"interfaces,omitempty"`
}

// UsageState is cumulative per-interface traffic since the last reset.
type UsageState struct {
	ResetAt    time.Time              `json:"reset_at"`
	Interfaces map[string]UsageCounts `json:"interfaces"`
}

// UsageCounts is RX/TX bytes since the last usage reset.
type UsageCounts struct {
	RXBytes uint64 `json:"rx_bytes"`
	TXBytes uint64 `json:"tx_bytes"`
}

// DataCapState is the persisted cellular / backup data-cap policy.
type DataCapState struct {
	Enabled    bool     `json:"enabled"`
	LimitValue float64  `json:"limit_value"`
	LimitUnit  string   `json:"limit_unit"`
	Interfaces []string `json:"interfaces"`
	Action     string   `json:"action"`
	Reached    bool     `json:"reached"`
	Override   bool     `json:"override"`
	Notified   bool     `json:"notified"`
}

// ThresholdsState is the live failover / probe policy edited from the Web UI.
type ThresholdsState struct {
	LatencyThresholdMs  float64 `json:"latency_threshold_ms"`
	PacketLossThreshold float64 `json:"packet_loss_threshold"`
	ProbeInterval       string  `json:"probe_interval"`
	Cooldown            string  `json:"cooldown"`
	RecoveryWindow      string  `json:"recovery_window"`
}

// AuthState stores a salted password hash for the Web UI. Plaintext is never saved.
type AuthState struct {
	Enabled      bool   `json:"enabled"`
	PasswordHash string `json:"password_hash,omitempty"`
}

// CellularSaverState is the persisted Cellular Saver policy, including secrets-free
// settings that must survive a daemon restart.
type CellularSaverState struct {
	Enabled         bool     `json:"enabled"`
	Interfaces      []string `json:"interfaces"`
	IntervalSeconds int      `json:"interval_seconds"`
}

// LoadState reads runtime overrides from path. A missing file or missing
// parent directory is treated as an empty overlay so development and test
// runs can start without /var/lib/netshift.
func LoadState(path string) (RuntimeState, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return RuntimeState{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return RuntimeState{}, nil
		}
		return RuntimeState{}, fmt.Errorf("read state %s: %w", path, err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return RuntimeState{}, nil
	}
	var st RuntimeState
	if err := json.Unmarshal(data, &st); err != nil {
		return RuntimeState{}, fmt.Errorf("parse state %s: %w", path, err)
	}
	if st.Notifications != nil {
		cloned := st.Notifications.Clone()
		cloned.Normalize()
		st.Notifications = &cloned
	}
	return st, nil
}

// ApplyState overlays saved runtime settings on top of config.yaml values.
func ApplyState(cfg Config, st RuntimeState) Config {
	if st.AutoDHCP != nil {
		cfg.AutoDHCP = *st.AutoDHCP
	}
	if st.CellularSaver != nil {
		cfg.EcoStandby = st.CellularSaver.Enabled
		cfg.CellularSaver.Enabled = BoolPtr(st.CellularSaver.Enabled)
		if st.CellularSaver.Interfaces != nil {
			cfg.CellularSaver.Interfaces = append([]string(nil), st.CellularSaver.Interfaces...)
		}
		if st.CellularSaver.IntervalSeconds > 0 {
			cfg.CellularSaver.IntervalSeconds = st.CellularSaver.IntervalSeconds
			cfg.Probes.StandbyProbeInterval = Duration(time.Duration(st.CellularSaver.IntervalSeconds) * time.Second)
		}
	} else if st.EcoStandby != nil {
		cfg.EcoStandby = *st.EcoStandby
		cfg.CellularSaver.Enabled = BoolPtr(*st.EcoStandby)
	}
	if st.Notifications != nil {
		cfg.Notifications = st.Notifications.Clone()
		cfg.Notifications.Normalize()
	}
	if st.Profile != nil {
		name := *st.Profile
		if _, ok := LookupProfile(name); ok {
			cfg.ApplyProfile(name)
		}
	}
	if st.Thresholds != nil {
		cfg = ApplyThresholds(cfg, *st.Thresholds)
	}
	if len(st.Interfaces) > 0 {
		cfg.Interfaces.Chain = append([]InterfaceConfig(nil), st.Interfaces...)
		cfg.NormalizeInterfaces()
	}
	if st.Hooks != nil {
		cfg.Hooks = *st.Hooks
		cfg.NormalizeHooks()
	}
	if st.DNS != nil {
		if strings.TrimSpace(st.DNS.Mode) != "" {
			cfg.DNS.Mode = st.DNS.Mode
		} else if st.DNS.Enabled != nil {
			cfg.DNS.Enabled = st.DNS.Enabled
			cfg.DNS.Mode = ""
		}
		if len(st.DNS.FallbackServers) > 0 {
			cfg.DNS.FallbackServers = append([]string(nil), st.DNS.FallbackServers...)
		}
		cfg.NormalizeDNS()
		if len(st.DNS.Interfaces) > 0 {
			for i := range cfg.Interfaces.Chain {
				if servers, ok := st.DNS.Interfaces[cfg.Interfaces.Chain[i].Name]; ok {
					cfg.Interfaces.Chain[i].DNS = append([]string(nil), servers...)
				}
			}
			cfg.NormalizeInterfaces()
		}
	}
	if st.NetworkManager != nil && ValidNetworkManagerMode(*st.NetworkManager) {
		cfg.NetworkManager = *st.NetworkManager
		cfg.NormalizeNetworkManager()
	}
	if st.LoadBalance != nil {
		cfg.LoadBalance.Mode = st.LoadBalance.Mode
		cfg.LoadBalance.AllowMetered = st.LoadBalance.AllowMetered
		if st.LoadBalance.OverflowMbps > 0 {
			cfg.LoadBalance.OverflowMbps = st.LoadBalance.OverflowMbps
		}
		if st.LoadBalance.OverflowLatencyMs > 0 {
			cfg.LoadBalance.OverflowLatencyMs = st.LoadBalance.OverflowLatencyMs
		}
		if st.LoadBalance.CooldownSec > 0 {
			cfg.LoadBalance.CooldownSec = st.LoadBalance.CooldownSec
		}
		if st.LoadBalance.Weights != nil {
			cfg.LoadBalance.Weights = map[string]int{}
			for name, weight := range st.LoadBalance.Weights {
				cfg.LoadBalance.Weights[name] = weight
			}
		}
		cfg.NormalizeLoadBalance()
	}
	if st.VPN != nil {
		cfg.VPN.Mode = st.VPN.Mode
		cfg.NormalizeVPN()
	}
	if st.Conntrack != nil {
		cfg.Conntrack.Mode = st.Conntrack.Mode
		cfg.NormalizeConntrack()
	}
	if st.IPv6 != nil {
		cfg.IPv6.Mode = st.IPv6.Mode
		cfg.NormalizeIPv6()
	}
	if st.RPFilter != nil {
		cfg.RPFilter.Mode = st.RPFilter.Mode
		cfg.NormalizeRPFilter()
	}
	if st.Recovery != nil {
		cfg.Recovery.Enabled = BoolPtr(st.Recovery.Enabled)
		if d, err := time.ParseDuration(st.Recovery.After); err == nil && d > 0 {
			cfg.Recovery.After = Duration(d)
		}
		if d, err := time.ParseDuration(st.Recovery.Cooldown); err == nil && d > 0 {
			cfg.Recovery.Cooldown = Duration(d)
		}
		if st.Recovery.MaxAttempts > 0 {
			cfg.Recovery.MaxAttempts = st.Recovery.MaxAttempts
		}
		if strings.TrimSpace(st.Recovery.Scope) != "" {
			cfg.Recovery.Scope = st.Recovery.Scope
		}
		if st.Recovery.Interfaces != nil {
			cfg.Recovery.Interfaces = append([]string(nil), st.Recovery.Interfaces...)
		}
		cfg.Recovery.HookCommand = st.Recovery.HookCommand
		if d, err := time.ParseDuration(st.Recovery.HookTimeout); err == nil && d > 0 {
			cfg.Recovery.HookTimeout = Duration(d)
		}
		if d, err := time.ParseDuration(st.Recovery.BackoffCap); err == nil && d > 0 {
			cfg.Recovery.BackoffCap = Duration(d)
		}
		if d, err := time.ParseDuration(st.Recovery.IntentWindow); err == nil && d > 0 {
			cfg.Recovery.IntentWindow = Duration(d)
		}
		cfg.NormalizeRecovery()
	}
	if st.WebLanguage != nil {
		lang := NormalizeWebLanguage(*st.WebLanguage)
		if lang == "" || ValidWebLanguage(lang) {
			cfg.Web.Language = lang
		}
	}
	if st.TrustUSBTether != nil {
		cfg.Web.TrustUSBTether = *st.TrustUSBTether
	}
	cfg.RefreshProfile()
	return cfg
}

// ApplyThresholds overlays validated UI thresholds onto cfg. Invalid values
// are ignored so a corrupt state file cannot prevent the daemon from starting.
func ApplyThresholds(cfg Config, th ThresholdsState) Config {
	if th.PacketLossThreshold > 0 && th.PacketLossThreshold <= 100 {
		cfg.Failover.PacketLossThreshold = th.PacketLossThreshold
	}
	if th.LatencyThresholdMs > 0 {
		cfg.Failover.LatencyThreshold = Duration(time.Duration(th.LatencyThresholdMs * float64(time.Millisecond)))
	}
	if d, err := time.ParseDuration(th.ProbeInterval); err == nil && d > 0 {
		cfg.Probes.Interval = Duration(d)
	}
	if d, err := time.ParseDuration(th.Cooldown); err == nil && d >= 0 {
		cfg.Failover.Cooldown = Duration(d)
	}
	if d, err := time.ParseDuration(th.RecoveryWindow); err == nil && d > 0 {
		cfg.Failover.RecoveryWindow = Duration(d)
	}
	return cfg
}

// ThresholdsFromConfig snapshots the live policy for state.json and the API.
func ThresholdsFromConfig(cfg Config) ThresholdsState {
	return ThresholdsState{
		LatencyThresholdMs:  float64(cfg.Failover.LatencyThreshold.Duration()) / float64(time.Millisecond),
		PacketLossThreshold: cfg.Failover.PacketLossThreshold,
		ProbeInterval:       cfg.Probes.Interval.String(),
		Cooldown:            cfg.Failover.Cooldown.String(),
		RecoveryWindow:      cfg.Failover.RecoveryWindow.String(),
	}
}

// OverlayStateFile loads cfg.StateFile when present and applies the overlay.
func OverlayStateFile(cfg Config) (Config, error) {
	st, err := LoadState(cfg.StateFile)
	if err != nil {
		return cfg, err
	}
	return ApplyState(cfg, st), nil
}

// RuntimeStateFromConfig snapshots the live settings that must survive restart.
func RuntimeStateFromConfig(cfg Config) RuntimeState {
	n := cfg.Notifications.Clone()
	n.Normalize()
	ifaces := append([]string(nil), cfg.CellularSaver.Interfaces...)
	return RuntimeState{
		AutoDHCP:   BoolPtr(cfg.AutoDHCP),
		EcoStandby: BoolPtr(cfg.EcoStandby),
		CellularSaver: &CellularSaverState{
			Enabled:         cfg.EcoStandby,
			Interfaces:      ifaces,
			IntervalSeconds: cfg.EcoIntervalSeconds(),
		},
		Notifications:  &n,
		Interfaces:     append([]InterfaceConfig(nil), cfg.Chain()...),
		Hooks:          hooksSnapshot(cfg.Hooks),
		DNS:            dnsSnapshot(cfg),
		Profile:        profileSnapshot(cfg),
		NetworkManager: networkManagerSnapshot(cfg),
		LoadBalance:    loadBalanceSnapshot(cfg),
		VPN:            vpnSnapshot(cfg),
		Conntrack:      conntrackSnapshot(cfg),
		IPv6:           ipv6Snapshot(cfg),
		RPFilter:       rpFilterSnapshot(cfg),
		Recovery:       recoverySnapshot(cfg),
		WebLanguage:    webLanguageSnapshot(cfg),
		TrustUSBTether: BoolPtr(cfg.Web.TrustUSBTether),
	}
}

func vpnSnapshot(cfg Config) *VPNState {
	cfg.NormalizeVPN()
	return &VPNState{Mode: cfg.VPN.Mode}
}

func conntrackSnapshot(cfg Config) *ConntrackState {
	cfg.NormalizeConntrack()
	return &ConntrackState{Mode: cfg.Conntrack.Mode}
}

func ipv6Snapshot(cfg Config) *IPv6State {
	cfg.NormalizeIPv6()
	return &IPv6State{Mode: cfg.IPv6.Mode}
}

func rpFilterSnapshot(cfg Config) *RPFilterState {
	cfg.NormalizeRPFilter()
	return &RPFilterState{Mode: cfg.RPFilter.Mode}
}

func recoverySnapshot(cfg Config) *RecoveryState {
	cfg.NormalizeRecovery()
	return &RecoveryState{
		Enabled:      cfg.Recovery.IsEnabled(),
		After:        cfg.Recovery.After.String(),
		Cooldown:     cfg.Recovery.Cooldown.String(),
		MaxAttempts:  cfg.Recovery.MaxAttempts,
		Scope:        cfg.Recovery.Scope,
		Interfaces:   append([]string(nil), cfg.Recovery.Interfaces...),
		HookCommand:  cfg.Recovery.HookCommand,
		HookTimeout:  cfg.Recovery.HookTimeout.String(),
		BackoffCap:   cfg.Recovery.BackoffCap.String(),
		IntentWindow: cfg.Recovery.IntentWindow.String(),
	}
}

func webLanguageSnapshot(cfg Config) *string {
	lang := NormalizeWebLanguage(cfg.Web.Language)
	return &lang
}

func loadBalanceSnapshot(cfg Config) *LoadBalanceState {
	cfg.NormalizeLoadBalance()
	weights := map[string]int{}
	for name, weight := range cfg.LoadBalance.Weights {
		weights[name] = weight
	}
	return &LoadBalanceState{
		Mode:              cfg.LoadBalance.Mode,
		AllowMetered:      cfg.LoadBalance.AllowMetered,
		OverflowMbps:      cfg.LoadBalance.OverflowMbps,
		OverflowLatencyMs: cfg.LoadBalance.OverflowLatencyMs,
		CooldownSec:       cfg.LoadBalance.CooldownSec,
		Weights:           weights,
	}
}

func profileSnapshot(cfg Config) *string {
	name := cfg.Profile
	if name == "" {
		name = cfg.DetectProfile()
	}
	return &name
}

func networkManagerSnapshot(cfg Config) *string {
	mode := cfg.NetworkManager
	if mode == "" {
		mode = NetworkManagerAuto
	}
	return &mode
}

func hooksSnapshot(h HooksConfig) *HooksConfig {
	out := h
	if h.Enabled != nil {
		out.Enabled = BoolPtr(*h.Enabled)
	}
	return &out
}

func dnsSnapshot(cfg Config) *DNSState {
	cfg.NormalizeDNS()
	ifaces := map[string][]string{}
	for _, iface := range cfg.Chain() {
		if len(iface.DNS) > 0 {
			ifaces[iface.Name] = append([]string(nil), iface.DNS...)
		}
	}
	return &DNSState{
		Mode:            cfg.DNS.Mode,
		FallbackServers: append([]string(nil), cfg.DNS.FallbackServers...),
		Interfaces:      ifaces,
	}
}

// SaveState writes runtime overrides atomically with 0600 permissions.
// Missing parent directories are created when possible. Callers should treat
// errors as non-fatal when the process can keep the setting in memory.
func SaveState(path string, st RuntimeState) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("state path is empty")
	}
	if st.Notifications != nil {
		cloned := st.Notifications.Clone()
		cloned.Normalize()
		st.Notifications = &cloned
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("encode state %s: %w", path, err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create state dir %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".netshift-state-*.json")
	if err != nil {
		return fmt.Errorf("create temp state %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp state %s: %w", path, err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp state %s: %w", path, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp state %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp state %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename state %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("chmod state %s: %w", path, err)
	}
	return nil
}
