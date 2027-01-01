package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/virtif"
	"gopkg.in/yaml.v3"
)

const (
	DefaultPath          = "/etc/netshift/config.yaml"
	DefaultSocket        = "/run/netshift/netshift.sock"
	DefaultHistoryPath   = "/var/lib/netshift/history.jsonl"
	DefaultStatePath     = "/var/lib/netshift/state.json"
	DefaultActiveMetric  = 100
	DefaultStandbyMetric = 500
	DefaultWebListen     = "127.0.0.1:8080"
	DefaultNtfyServer    = "https://ntfy.sh"
	DefaultEmailPort     = 587
	DefaultPushoverAPI   = "https://api.pushover.net"
	DefaultGotifyPrio    = 5
	MaskedSecret         = "********"
	ClearSecret          = "__clear__"
)

type Config struct {
	Interfaces     InterfacesConfig    `yaml:"interfaces"`
	Probes         ProbesConfig        `yaml:"probes"`
	Failover       FailoverConfig      `yaml:"failover"`
	Routing        RoutingConfig       `yaml:"routing"`
	API            APIConfig           `yaml:"api"`
	Web            WebConfig           `yaml:"web"`
	History        HistoryConfig       `yaml:"history"`
	Hooks          HooksConfig         `yaml:"hooks"`
	Notifications  NotificationsConfig `yaml:"notifications"`
	Log            LogConfig           `yaml:"log"`
	AutoDHCP       bool                `yaml:"auto_dhcp"`
	AutoDetectUSB  bool                `yaml:"auto_detect_usb"`
	EcoStandby     bool                `yaml:"eco_standby"`
	CellularSaver  CellularSaverConfig `yaml:"cellular_saver"`
	StateFile      string              `yaml:"state_file"`
	DNS            DNSConfig           `yaml:"dns"`
	Prometheus     PrometheusConfig    `yaml:"prometheus"`
	Profile        string              `yaml:"profile"`
	NetworkManager string              `yaml:"network_manager"`
	LoadBalance    LoadBalanceConfig   `yaml:"load_balance"`
	VPN            VPNConfig           `yaml:"vpn"`
	Conntrack      ConntrackConfig     `yaml:"conntrack"`
	IPv6           IPv6Config          `yaml:"ipv6"`
	RPFilter       RPFilterConfig      `yaml:"rp_filter"`
	Recovery       RecoveryConfig      `yaml:"recovery"`
}

// RecoveryConfig controls automatic USB / cellular modem interface recovery.
// Enabled is a pointer so an omitted YAML key defaults to on, while an
// explicit false stays off.
type RecoveryConfig struct {
	Enabled      *bool    `yaml:"enabled" json:"enabled,omitempty"`
	After        Duration `yaml:"after" json:"after,omitempty"`
	Cooldown     Duration `yaml:"cooldown" json:"cooldown,omitempty"`
	MaxAttempts  int      `yaml:"max_attempts" json:"max_attempts,omitempty"`
	Scope        string   `yaml:"scope" json:"scope,omitempty"`
	Interfaces   []string `yaml:"interfaces,omitempty" json:"interfaces,omitempty"`
	HookCommand  string   `yaml:"hook_command,omitempty" json:"hook_command,omitempty"`
	HookTimeout  Duration `yaml:"hook_timeout,omitempty" json:"hook_timeout,omitempty"`
	BackoffCap   Duration `yaml:"backoff_cap,omitempty" json:"backoff_cap,omitempty"`
	IntentWindow Duration `yaml:"intent_window,omitempty" json:"intent_window,omitempty"`
}

// IsEnabled reports whether auto-recovery is on. Omitted means enabled.
func (r RecoveryConfig) IsEnabled() bool {
	return r.Enabled == nil || *r.Enabled
}

// RPFilterConfig controls automatic Linux reverse-path filtering.
type RPFilterConfig struct {
	Mode string `yaml:"mode" json:"mode"`
}

// IPv6Config controls dual-stack default-route failover.
type IPv6Config struct {
	Mode string `yaml:"mode" json:"mode"`
}

// ConntrackConfig controls targeted NAT conntrack cleanup after WAN failover.
type ConntrackConfig struct {
	Mode string `yaml:"mode" json:"mode"`
}

// VPNConfig controls automatic VPN coexistence and protection.
type VPNConfig struct {
	Mode string `yaml:"mode" json:"mode"`
}

// LoadBalanceConfig is the optional local ECMP / Smart Overflow policy.
type LoadBalanceConfig struct {
	Mode              string         `yaml:"mode" json:"mode"`
	AllowMetered      bool           `yaml:"allow_metered" json:"allow_metered"`
	OverflowMbps      float64        `yaml:"overflow_mbps" json:"overflow_mbps"`
	OverflowLatencyMs float64        `yaml:"overflow_latency_ms" json:"overflow_latency_ms"`
	CooldownSec       int            `yaml:"cooldown_sec" json:"cooldown_sec"`
	Weights           map[string]int `yaml:"weights,omitempty" json:"weights,omitempty"`
}

// CellularSaverConfig is the user-facing Eco Standby / Cellular Saver policy.
// Enabled is a pointer so an omitted YAML key can follow the legacy
// eco_standby bool, while an explicit false stays off.
type CellularSaverConfig struct {
	Enabled         *bool    `yaml:"enabled" json:"enabled,omitempty"`
	Interfaces      []string `yaml:"interfaces" json:"interfaces"`
	IntervalSeconds int      `yaml:"interval_seconds" json:"interval_seconds"`
}

type InterfacesConfig struct {
	Primary InterfaceConfig   `yaml:"primary"`
	Backup  InterfaceConfig   `yaml:"backup"`
	Chain   []InterfaceConfig `yaml:"chain,omitempty"`
}

type InterfaceConfig struct {
	Name    string   `yaml:"name"`
	Gateway string   `yaml:"gateway"`
	DNS     []string `yaml:"dns,omitempty"`
}

const (
	DNSModeAuto = "auto"
	DNSModeOff  = "off"
)

// DefaultDNSFallbackServers are public resolvers used when the active WAN DNS
// is missing or unreachable after failover.
var DefaultDNSFallbackServers = []string{"1.1.1.1", "8.8.8.8", "9.9.9.9"}

// DNSConfig controls Linux DNS failover compatibility.
// Mode defaults to auto when the dns block is omitted. Legacy dns.enabled is
// still accepted so existing configs keep loading unchanged.
type DNSConfig struct {
	Mode            string   `yaml:"mode,omitempty" json:"mode,omitempty"`
	FallbackServers []string `yaml:"fallback_servers,omitempty" json:"fallback_servers,omitempty"`
	Enabled         *bool    `yaml:"enabled,omitempty" json:"enabled,omitempty"`
}

// PrometheusConfig toggles the /metrics scrape endpoint.
type PrometheusConfig struct {
	Enabled *bool `yaml:"enabled"`
}

func (p PrometheusConfig) IsEnabled() bool {
	return p.Enabled == nil || *p.Enabled
}

type ProbesConfig struct {
	Targets              []string `yaml:"targets"`
	Interval             Duration `yaml:"interval"`
	Timeout              Duration `yaml:"timeout"`
	Methods              []string `yaml:"methods"`
	TCPPorts             []int    `yaml:"tcp_ports"`
	Window               Duration `yaml:"window"`
	StandbyProbeInterval Duration `yaml:"standby_probe_interval"`
}

type FailoverConfig struct {
	PacketLossThreshold float64  `yaml:"packet_loss_threshold"`
	LatencyThreshold    Duration `yaml:"latency_threshold"`
	MinSamples          int      `yaml:"min_samples"`
	Cooldown            Duration `yaml:"cooldown"`
	RecoveryWindow      Duration `yaml:"recovery_window"`
}

type RoutingConfig struct {
	ActiveMetric   int      `yaml:"active_metric"`
	StandbyMetric  int      `yaml:"standby_metric"`
	ReconcileEvery Duration `yaml:"reconcile_every"`
}

type APIConfig struct {
	Socket    string `yaml:"socket"`
	TCPListen string `yaml:"tcp_listen"`
}

// WebConfig controls the embedded dashboard and mobile PWA.
type WebConfig struct {
	Enabled        bool   `yaml:"enabled"`
	Listen         string `yaml:"listen"`
	Password       string `yaml:"password"`
	Token          string `yaml:"token"`
	Language       string `yaml:"language"`
	TrustUSBTether bool   `yaml:"trust_usb_tether"`
}

func (w WebConfig) AuthRequired() bool {
	return strings.TrimSpace(w.Password) != "" || strings.TrimSpace(w.Token) != ""
}

type HistoryConfig struct {
	Size int    `yaml:"size"`
	Path string `yaml:"path"`
}

type HooksConfig struct {
	Enabled         *bool    `yaml:"enabled" json:"enabled,omitempty"`
	OnSwitch        string   `yaml:"on_switch" json:"on_switch,omitempty"`
	OnSwitchTimeout Duration `yaml:"on_switch_timeout" json:"on_switch_timeout,omitempty"`
	OnFailover      string   `yaml:"on_failover" json:"on_failover,omitempty"`
	OnFailback      string   `yaml:"on_failback" json:"on_failback,omitempty"`
	OnDegraded      string   `yaml:"on_degraded" json:"on_degraded,omitempty"`
	Timeout         Duration `yaml:"timeout" json:"timeout,omitempty"`
}

func (h HooksConfig) IsEnabled() bool {
	return h.Enabled == nil || *h.Enabled
}

func (h HooksConfig) TimeoutDuration() time.Duration {
	if h.Timeout.Duration() > 0 {
		return h.Timeout.Duration()
	}
	if h.OnSwitchTimeout.Duration() > 0 {
		return h.OnSwitchTimeout.Duration()
	}
	return 15 * time.Second
}

type LogConfig struct {
	Level string `yaml:"level"`
}

// NotificationsConfig controls outbound alerts for failover and link events.
// Enabled is a pointer so an omitted YAML key can default to on when any
// channel is already enabled, while an explicit false mutes every channel
// without discarding saved credentials.
type NotificationsConfig struct {
	Enabled  *bool                    `yaml:"enabled" json:"enabled"`
	Events   NotificationEventsConfig `yaml:"events" json:"events"`
	Discord  DiscordNotifyConfig      `yaml:"discord" json:"discord"`
	Telegram TelegramNotifyConfig     `yaml:"telegram" json:"telegram"`
	Ntfy     NtfyNotifyConfig         `yaml:"ntfy" json:"ntfy"`
	Webhook  WebhookNotifyConfig      `yaml:"webhook" json:"webhook"`
	Slack    SlackNotifyConfig        `yaml:"slack" json:"slack"`
	Email    EmailNotifyConfig        `yaml:"email" json:"email"`
	Pushover PushoverNotifyConfig     `yaml:"pushover" json:"pushover"`
	Gotify   GotifyNotifyConfig       `yaml:"gotify" json:"gotify"`
	Teams    TeamsNotifyConfig        `yaml:"teams" json:"teams"`
}

type NotificationEventsConfig struct {
	Failover bool `yaml:"failover" json:"failover"`
	Failback bool `yaml:"failback" json:"failback"`
	Manual   bool `yaml:"manual" json:"manual"`
	LinkDown bool `yaml:"link_down" json:"link_down"`
	LinkUp   bool `yaml:"link_up" json:"link_up"`
}

type DiscordNotifyConfig struct {
	Enabled    bool   `yaml:"enabled" json:"enabled"`
	WebhookURL string `yaml:"webhook_url" json:"webhook_url"`
}

type TelegramNotifyConfig struct {
	Enabled  bool   `yaml:"enabled" json:"enabled"`
	BotToken string `yaml:"bot_token" json:"bot_token"`
	ChatID   string `yaml:"chat_id" json:"chat_id"`
}

type NtfyNotifyConfig struct {
	Enabled   bool   `yaml:"enabled" json:"enabled"`
	ServerURL string `yaml:"server_url" json:"server_url"`
	Topic     string `yaml:"topic" json:"topic"`
	Token     string `yaml:"token" json:"token"`
	Priority  string `yaml:"priority" json:"priority"`
}

type WebhookNotifyConfig struct {
	Enabled bool              `yaml:"enabled" json:"enabled"`
	URL     string            `yaml:"url" json:"url"`
	Headers map[string]string `yaml:"headers" json:"headers"`
}

type SlackNotifyConfig struct {
	Enabled    bool   `yaml:"enabled" json:"enabled"`
	WebhookURL string `yaml:"webhook_url" json:"webhook_url"`
}

type EmailNotifyConfig struct {
	Enabled  bool   `yaml:"enabled" json:"enabled"`
	Host     string `yaml:"host" json:"host"`
	Port     int    `yaml:"port" json:"port"`
	Username string `yaml:"username" json:"username"`
	Password string `yaml:"password" json:"password"`
	From     string `yaml:"from" json:"from"`
	To       string `yaml:"to" json:"to"`
}

type PushoverNotifyConfig struct {
	Enabled  bool   `yaml:"enabled" json:"enabled"`
	APIToken string `yaml:"api_token" json:"api_token"`
	UserKey  string `yaml:"user_key" json:"user_key"`
	Priority string `yaml:"priority" json:"priority"`
}

type GotifyNotifyConfig struct {
	Enabled   bool   `yaml:"enabled" json:"enabled"`
	ServerURL string `yaml:"server_url" json:"server_url"`
	AppToken  string `yaml:"app_token" json:"app_token"`
	Priority  *int   `yaml:"priority" json:"priority,omitempty"`
}

type TeamsNotifyConfig struct {
	Enabled    bool   `yaml:"enabled" json:"enabled"`
	WebhookURL string `yaml:"webhook_url" json:"webhook_url"`
}

func BoolPtr(v bool) *bool { return &v }

func defaultNotifications() NotificationsConfig {
	return NotificationsConfig{
		Events: NotificationEventsConfig{
			Failover: true,
			Failback: true,
			Manual:   true,
			LinkDown: true,
			LinkUp:   true,
		},
		Ntfy: NtfyNotifyConfig{
			ServerURL: DefaultNtfyServer,
		},
	}
}

func (n NotificationsConfig) MasterEnabled() bool {
	return n.Enabled != nil && *n.Enabled
}

func (n NotificationsConfig) AnyChannelEnabled() bool {
	return n.Discord.Enabled || n.Telegram.Enabled || n.Ntfy.Enabled || n.Webhook.Enabled ||
		n.Slack.Enabled || n.Email.Enabled || n.Pushover.Enabled || n.Gotify.Enabled || n.Teams.Enabled
}

func (n NotificationsConfig) Clone() NotificationsConfig {
	out := n
	if n.Enabled != nil {
		out.Enabled = BoolPtr(*n.Enabled)
	}
	if n.Webhook.Headers != nil {
		out.Webhook.Headers = make(map[string]string, len(n.Webhook.Headers))
		for k, v := range n.Webhook.Headers {
			out.Webhook.Headers[k] = v
		}
	}
	if n.Gotify.Priority != nil {
		p := *n.Gotify.Priority
		out.Gotify.Priority = &p
	}
	return out
}

// Normalize fills omitted notification defaults after YAML load.
func (n *NotificationsConfig) Normalize() {
	if strings.TrimSpace(n.Ntfy.ServerURL) == "" {
		n.Ntfy.ServerURL = DefaultNtfyServer
	}
	if n.Enabled == nil {
		n.Enabled = BoolPtr(n.AnyChannelEnabled())
	}
	if n.Webhook.Headers == nil {
		n.Webhook.Headers = map[string]string{}
	}
	if n.Email.Port <= 0 {
		n.Email.Port = DefaultEmailPort
	}
}

func Defaults() Config {
	cfg := Config{
		Interfaces: InterfacesConfig{
			Primary: InterfaceConfig{Name: "eth0"},
			Backup:  InterfaceConfig{Name: "usb0"},
		},
		Probes: ProbesConfig{
			Targets:              []string{"1.1.1.1", "8.8.8.8", "9.9.9.9"},
			Interval:             Duration(2 * time.Second),
			Timeout:              Duration(1 * time.Second),
			Methods:              []string{"tcp", "icmp"},
			TCPPorts:             []int{443, 53},
			Window:               Duration(30 * time.Second),
			StandbyProbeInterval: Duration(30 * time.Second),
		},
		Failover: FailoverConfig{
			PacketLossThreshold: 20,
			LatencyThreshold:    Duration(150 * time.Millisecond),
			MinSamples:          5,
			Cooldown:            Duration(30 * time.Second),
			RecoveryWindow:      Duration(60 * time.Second),
		},
		Routing: RoutingConfig{
			ActiveMetric:   DefaultActiveMetric,
			StandbyMetric:  DefaultStandbyMetric,
			ReconcileEvery: Duration(5 * time.Second),
		},
		API: APIConfig{
			Socket: DefaultSocket,
		},
		Web: WebConfig{
			Enabled: true,
			Listen:  DefaultWebListen,
		},
		History: HistoryConfig{
			Size: 100,
			Path: DefaultHistoryPath,
		},
		Hooks: HooksConfig{
			Enabled:         BoolPtr(true),
			OnSwitchTimeout: Duration(10 * time.Second),
			Timeout:         Duration(15 * time.Second),
		},
		Prometheus: PrometheusConfig{
			Enabled: BoolPtr(true),
		},
		Notifications: defaultNotifications(),
		Log: LogConfig{
			Level: "info",
		},
		AutoDHCP:      true,
		AutoDetectUSB: true,
		EcoStandby:    true,
		CellularSaver: CellularSaverConfig{
			Enabled:         BoolPtr(true),
			Interfaces:      []string{},
			IntervalSeconds: 30,
		},
		StateFile:      DefaultStatePath,
		Profile:        ProfileBalanced,
		NetworkManager: NetworkManagerAuto,
		LoadBalance: LoadBalanceConfig{
			Mode:              "off",
			AllowMetered:      false,
			OverflowMbps:      40,
			OverflowLatencyMs: 80,
			CooldownSec:       30,
			Weights:           map[string]int{},
		},
		VPN: VPNConfig{
			Mode: "auto",
		},
		Conntrack: ConntrackConfig{
			Mode: "auto",
		},
		IPv6: IPv6Config{
			Mode: "auto",
		},
		RPFilter: RPFilterConfig{
			Mode: "auto",
		},
		Recovery: RecoveryConfig{
			Enabled:      BoolPtr(true),
			After:        Duration(30 * time.Second),
			Cooldown:     Duration(120 * time.Second),
			MaxAttempts:  5,
			Scope:        "usb",
			Interfaces:   []string{},
			HookTimeout:  Duration(15 * time.Second),
			BackoffCap:   Duration(15 * time.Minute),
			IntentWindow: Duration(60 * time.Second),
		},
		DNS: DNSConfig{
			Mode:            DNSModeAuto,
			FallbackServers: append([]string(nil), DefaultDNSFallbackServers...),
		},
	}
	cfg.Notifications.Normalize()
	cfg.NormalizeCellularSaver()
	cfg.NormalizeInterfaces()
	cfg.NormalizeHooks()
	cfg.NormalizeNetworkManager()
	cfg.NormalizeProfile()
	cfg.NormalizeLoadBalance()
	cfg.NormalizeVPN()
	cfg.NormalizeConntrack()
	cfg.NormalizeIPv6()
	cfg.NormalizeRPFilter()
	cfg.NormalizeRecovery()
	cfg.NormalizeDNS()
	cfg.NormalizeWebLanguage()
	return cfg
}

func Load(path string) (Config, error) {
	cfg := Defaults()
	// Defaults synthesize a chain from eth0/usb0. Clear it so a legacy
	// primary+backup file can rebuild the chain from the names in YAML.
	cfg.Interfaces.Chain = nil
	// Leave master unset so an omitted notifications.enabled key can turn on
	// automatically when a channel is already enabled in the file.
	cfg.Notifications.Enabled = nil
	// Leave nested enabled unset so an omitted cellular_saver.enabled key
	// follows the legacy eco_standby bool.
	cfg.CellularSaver.Enabled = nil
	// Leave profile unset so an omitted key keeps YAML thresholds as-is
	// instead of re-applying the balanced preset over custom values.
	cfg.Profile = ""
	cfg.NetworkManager = ""
	// Leave DNS unset so an omitted block defaults to auto, while a legacy
	// dns.enabled key can still map onto mode without fighting Defaults().
	cfg.DNS = DNSConfig{}
	// Leave recovery.enabled unset so an omitted key defaults to on after load.
	cfg.Recovery.Enabled = nil
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config %s: %w", path, err)
	}
	return decodeAndValidate(path, data, cfg)
}

// LoadBytes parses and validates a config document without reading a file.
func LoadBytes(pathHint string, data []byte) (Config, error) {
	cfg := Defaults()
	cfg.Interfaces.Chain = nil
	cfg.Notifications.Enabled = nil
	cfg.CellularSaver.Enabled = nil
	cfg.Profile = ""
	cfg.NetworkManager = ""
	cfg.DNS = DNSConfig{}
	cfg.Recovery.Enabled = nil
	if strings.TrimSpace(pathHint) == "" {
		pathHint = "config"
	}
	return decodeAndValidate(pathHint, data, cfg)
}

func decodeAndValidate(path string, data []byte, cfg Config) (Config, error) {
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	cfg.Notifications.Normalize()
	if strings.TrimSpace(cfg.StateFile) == "" {
		cfg.StateFile = DefaultStatePath
	}
	cfg.NormalizeCellularSaver()
	cfg.NormalizeInterfaces()
	cfg.NormalizeHooks()
	cfg.NormalizeNetworkManager()
	cfg.NormalizeProfile()
	cfg.NormalizeLoadBalance()
	cfg.NormalizeVPN()
	cfg.NormalizeConntrack()
	cfg.NormalizeIPv6()
	cfg.NormalizeRPFilter()
	cfg.NormalizeRecovery()
	cfg.NormalizeDNS()
	cfg.NormalizeWebLanguage()
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) Validate() error {
	var errs []string

	primary := strings.TrimSpace(c.Interfaces.Primary.Name)
	backup := strings.TrimSpace(c.Interfaces.Backup.Name)
	if primary == "" {
		errs = append(errs, "interfaces.primary.name is required")
	}
	if virtif.IsVirtualContainerOrVMInterface(primary) {
		errs = append(errs, "interfaces.primary.name cannot be a container or VM virtual interface")
	}
	if virtif.IsVirtualContainerOrVMInterface(backup) {
		errs = append(errs, "interfaces.backup.name cannot be a container or VM virtual interface")
	}
	if backup == "" {
		errs = append(errs, "interfaces.backup.name is required")
	}
	if primary != "" && primary == backup && !strings.EqualFold(primary, "auto") {
		errs = append(errs, "interfaces.primary.name and interfaces.backup.name must be different")
	}
	if gw := strings.TrimSpace(c.Interfaces.Primary.Gateway); gw != "" && net.ParseIP(gw) == nil {
		errs = append(errs, "interfaces.primary.gateway must be an IP address")
	}
	if gw := strings.TrimSpace(c.Interfaces.Backup.Gateway); gw != "" && net.ParseIP(gw) == nil {
		errs = append(errs, "interfaces.backup.gateway must be an IP address")
	}

	if len(c.Probes.Targets) == 0 {
		errs = append(errs, "probes.targets must contain at least one address")
	}
	for _, t := range c.Probes.Targets {
		if net.ParseIP(strings.TrimSpace(t)) == nil {
			errs = append(errs, fmt.Sprintf("probes.targets entry %q must be an IP address (hostnames are rejected so probes never depend on DNS)", t))
		}
	}
	if c.Probes.Interval.Duration() <= 0 {
		errs = append(errs, "probes.interval must be > 0")
	}
	if c.Probes.Timeout.Duration() <= 0 {
		errs = append(errs, "probes.timeout must be > 0")
	}
	if c.Probes.Timeout.Duration() > c.Probes.Interval.Duration() {
		errs = append(errs, "probes.timeout must be <= probes.interval")
	}
	if c.Probes.Window.Duration() < c.Probes.Interval.Duration() {
		errs = append(errs, "probes.window must be >= probes.interval")
	}
	if c.Probes.StandbyProbeInterval.Duration() <= 0 {
		errs = append(errs, "probes.standby_probe_interval must be > 0")
	}
	if c.CellularSaver.IntervalSeconds < 5 || c.CellularSaver.IntervalSeconds > 300 {
		errs = append(errs, "cellular_saver.interval_seconds must be between 5 and 300")
	}
	if c.Probes.StandbyProbeInterval.Duration() > 0 && c.Probes.StandbyProbeInterval.Duration() < c.Probes.Interval.Duration() {
		errs = append(errs, "probes.standby_probe_interval must be >= probes.interval")
	}
	if len(c.Probes.Methods) == 0 {
		errs = append(errs, "probes.methods must include tcp and/or icmp")
	}
	seenMethod := map[string]bool{}
	for _, m := range c.Probes.Methods {
		switch strings.ToLower(strings.TrimSpace(m)) {
		case "tcp", "icmp":
			seenMethod[strings.ToLower(strings.TrimSpace(m))] = true
		default:
			errs = append(errs, fmt.Sprintf("probes.methods entry %q is invalid (use tcp or icmp)", m))
		}
	}
	if seenMethod["tcp"] {
		if len(c.Probes.TCPPorts) == 0 {
			errs = append(errs, "probes.tcp_ports must contain at least one port when tcp probing is enabled")
		}
		for _, p := range c.Probes.TCPPorts {
			if p < 1 || p > 65535 {
				errs = append(errs, fmt.Sprintf("probes.tcp_ports entry %d is out of range", p))
			}
		}
	}

	if c.Failover.PacketLossThreshold <= 0 || c.Failover.PacketLossThreshold > 100 {
		errs = append(errs, "failover.packet_loss_threshold must be in (0, 100]")
	}
	if c.Failover.LatencyThreshold.Duration() <= 0 {
		errs = append(errs, "failover.latency_threshold must be > 0")
	}
	if c.Failover.MinSamples < 1 {
		errs = append(errs, "failover.min_samples must be >= 1")
	}
	if c.Failover.Cooldown.Duration() < 0 {
		errs = append(errs, "failover.cooldown must be >= 0")
	}
	if c.Failover.RecoveryWindow.Duration() <= 0 {
		errs = append(errs, "failover.recovery_window must be > 0")
	}

	if c.Routing.ActiveMetric < 0 || c.Routing.StandbyMetric < 0 {
		errs = append(errs, "routing metrics must be >= 0")
	}
	if c.Routing.ActiveMetric >= c.Routing.StandbyMetric {
		errs = append(errs, "routing.active_metric must be lower than routing.standby_metric")
	}
	if c.Routing.ReconcileEvery.Duration() <= 0 {
		errs = append(errs, "routing.reconcile_every must be > 0")
	}

	if strings.TrimSpace(c.API.Socket) == "" {
		errs = append(errs, "api.socket is required")
	}
	if listen := strings.TrimSpace(c.API.TCPListen); listen != "" {
		host, port, err := net.SplitHostPort(listen)
		if err != nil {
			errs = append(errs, "api.tcp_listen must be host:port")
		} else {
			if port == "" {
				errs = append(errs, "api.tcp_listen must include a port")
			}
			ip := net.ParseIP(host)
			if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
				errs = append(errs, "api.tcp_listen must bind to localhost or a loopback address")
			}
		}
	}

	if c.Web.Enabled {
		listen := strings.TrimSpace(c.Web.Listen)
		if listen == "" {
			errs = append(errs, "web.listen is required when web.enabled is true")
		} else if host, port, err := net.SplitHostPort(listen); err != nil {
			errs = append(errs, "web.listen must be host:port")
		} else {
			if port == "" {
				errs = append(errs, "web.listen must include a port")
			}
			if host != "" && host != "localhost" && net.ParseIP(host) == nil {
				errs = append(errs, "web.listen host must be an IP address, localhost, or empty for all interfaces")
			}
		}
	}
	if lang := strings.TrimSpace(c.Web.Language); lang != "" && !ValidWebLanguage(lang) {
		errs = append(errs, "web.language must be empty, auto, or one of en, he, ar, ru, es, pt, fr, de, zh")
	}

	if c.History.Size < 1 {
		errs = append(errs, "history.size must be >= 1")
	}
	if c.Hooks.OnSwitchTimeout.Duration() <= 0 {
		errs = append(errs, "hooks.on_switch_timeout must be > 0")
	}
	if c.Hooks.Timeout.Duration() < 0 {
		errs = append(errs, "hooks.timeout must be >= 0")
	}
	errs = append(errs, validateInterfaceChain(c)...)

	switch strings.ToLower(c.Log.Level) {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, "log.level must be debug, info, warn, or error")
	}

	if !ValidConfigProfile(c.Profile) && strings.ToLower(strings.TrimSpace(c.Profile)) != ProfileCustom {
		errs = append(errs, "profile must be balanced, gaming, or server")
	}
	if !ValidNetworkManagerMode(c.NetworkManager) {
		errs = append(errs, "network_manager must be auto, enabled, or disabled")
	}
	errs = append(errs, validateLoadBalance(c.LoadBalance)...)
	if !validVPNMode(c.VPN.Mode) {
		errs = append(errs, "vpn.mode must be auto, protect, or off")
	}
	if !validConntrackMode(c.Conntrack.Mode) {
		errs = append(errs, "conntrack.mode must be auto or off")
	}
	if !validIPv6Mode(c.IPv6.Mode) {
		errs = append(errs, "ipv6.mode must be auto or off")
	}
	if !validRPFilterMode(c.RPFilter.Mode) {
		errs = append(errs, "rp_filter.mode must be auto or off")
	}
	errs = append(errs, validateRecovery(c.Recovery)...)
	errs = append(errs, validateDNS(c.DNS)...)

	errs = append(errs, validateNotifications(c.Notifications)...)

	if len(errs) > 0 {
		return fmt.Errorf("invalid config:\n  - %s", strings.Join(errs, "\n  - "))
	}
	return nil
}

func (c Config) HasMethod(name string) bool {
	for _, m := range c.Probes.Methods {
		if strings.EqualFold(strings.TrimSpace(m), name) {
			return true
		}
	}
	return false
}

func (c Config) InterfaceNames() (primary, backup string) {
	chain := c.Chain()
	if len(chain) == 0 {
		return c.Interfaces.Primary.Name, c.Interfaces.Backup.Name
	}
	primary = chain[0].Name
	backup = chain[len(chain)-1].Name
	if c.Interfaces.Primary.Name != "" {
		primary = c.Interfaces.Primary.Name
		if len(chain) > 0 && !strings.EqualFold(c.Interfaces.Primary.Name, "auto") {
			primary = chain[0].Name
		}
	}
	if c.Interfaces.Backup.Name != "" {
		backup = c.Interfaces.Backup.Name
		if len(chain) > 1 && !strings.EqualFold(c.Interfaces.Backup.Name, "auto") {
			backup = chain[len(chain)-1].Name
		}
	}
	return primary, backup
}

// Chain returns the ordered WAN list, synthesizing primary+backup when omitted.
func (c Config) Chain() []InterfaceConfig {
	if len(c.Interfaces.Chain) > 0 {
		out := make([]InterfaceConfig, len(c.Interfaces.Chain))
		copy(out, c.Interfaces.Chain)
		return out
	}
	return []InterfaceConfig{c.Interfaces.Primary, c.Interfaces.Backup}
}

// ChainNames returns interface names in priority order.
func (c Config) ChainNames() []string {
	chain := c.Chain()
	out := make([]string, 0, len(chain))
	for _, iface := range chain {
		name := strings.TrimSpace(iface.Name)
		if name != "" {
			out = append(out, name)
		}
	}
	return out
}

// NormalizeInterfaces fills the priority chain from legacy primary/backup keys
// and keeps those keys aligned with the first and last chain entries.
func (c *Config) NormalizeInterfaces() {
	if len(c.Interfaces.Chain) == 0 {
		c.Interfaces.Chain = []InterfaceConfig{c.Interfaces.Primary, c.Interfaces.Backup}
	}
	cleaned := make([]InterfaceConfig, 0, len(c.Interfaces.Chain))
	seen := map[string]bool{}
	for _, iface := range c.Interfaces.Chain {
		iface.Name = strings.TrimSpace(iface.Name)
		iface.Gateway = strings.TrimSpace(iface.Gateway)
		iface.DNS = uniqueNonEmpty(iface.DNS)
		if iface.Name == "" {
			continue
		}
		key := strings.ToLower(iface.Name)
		if seen[key] && !strings.EqualFold(iface.Name, "auto") {
			continue
		}
		seen[key] = true
		cleaned = append(cleaned, iface)
	}
	if len(cleaned) == 0 {
		cleaned = []InterfaceConfig{c.Interfaces.Primary, c.Interfaces.Backup}
	}
	c.Interfaces.Chain = cleaned
	if len(cleaned) > 0 && strings.TrimSpace(c.Interfaces.Primary.Name) == "" {
		c.Interfaces.Primary = cleaned[0]
	}
	if len(cleaned) > 0 {
		if strings.TrimSpace(c.Interfaces.Primary.Name) == "" || !strings.EqualFold(c.Interfaces.Primary.Name, "auto") {
			c.Interfaces.Primary.Name = cleaned[0].Name
		}
		if cleaned[0].Gateway != "" {
			c.Interfaces.Primary.Gateway = cleaned[0].Gateway
		}
		if len(cleaned[0].DNS) > 0 {
			c.Interfaces.Primary.DNS = append([]string(nil), cleaned[0].DNS...)
		}
		last := cleaned[len(cleaned)-1]
		if strings.TrimSpace(c.Interfaces.Backup.Name) == "" || !strings.EqualFold(c.Interfaces.Backup.Name, "auto") {
			c.Interfaces.Backup.Name = last.Name
		}
		if last.Gateway != "" {
			c.Interfaces.Backup.Gateway = last.Gateway
		}
		if len(last.DNS) > 0 {
			c.Interfaces.Backup.DNS = append([]string(nil), last.DNS...)
		}
	}
}

func (c *Config) NormalizeHooks() {
	if c.Hooks.Enabled == nil {
		c.Hooks.Enabled = BoolPtr(true)
	}
	if c.Hooks.Timeout.Duration() <= 0 {
		c.Hooks.Timeout = Duration(15 * time.Second)
	}
	if c.Hooks.OnSwitchTimeout.Duration() <= 0 {
		c.Hooks.OnSwitchTimeout = Duration(10 * time.Second)
	}
}

func validateInterfaceChain(c Config) []string {
	var errs []string
	chain := c.Chain()
	if len(chain) < 2 {
		errs = append(errs, "interfaces chain must contain at least two WANs")
	}
	seen := map[string]bool{}
	for i, iface := range chain {
		name := strings.TrimSpace(iface.Name)
		if name == "" {
			errs = append(errs, fmt.Sprintf("interfaces.chain[%d].name is required", i))
			continue
		}
		if virtif.IsVirtualContainerOrVMInterface(name) {
			errs = append(errs, fmt.Sprintf("interfaces.chain[%d].name %q is a container or VM virtual interface and cannot be used as a WAN", i, name))
		}
		key := strings.ToLower(name)
		if seen[key] && !strings.EqualFold(name, "auto") {
			errs = append(errs, fmt.Sprintf("duplicate interface name %q", name))
		}
		seen[key] = true
		if gw := strings.TrimSpace(iface.Gateway); gw != "" && net.ParseIP(gw) == nil {
			errs = append(errs, fmt.Sprintf("interfaces.chain[%d].gateway must be an IP address", i))
		}
		for _, dns := range iface.DNS {
			if net.ParseIP(strings.TrimSpace(dns)) == nil {
				errs = append(errs, fmt.Sprintf("interfaces.chain[%d].dns entry %q must be an IP address", i, dns))
			}
		}
	}
	return errs
}

func validateNotifications(n NotificationsConfig) []string {
	var errs []string
	if n.Discord.Enabled && strings.TrimSpace(n.Discord.WebhookURL) == "" {
		errs = append(errs, "notifications.discord.webhook_url is required when Discord is enabled")
	}
	if u := strings.TrimSpace(n.Discord.WebhookURL); u != "" && !validHTTPURL(u) {
		errs = append(errs, "notifications.discord.webhook_url must be an http or https URL")
	}
	if n.Telegram.Enabled {
		if strings.TrimSpace(n.Telegram.BotToken) == "" {
			errs = append(errs, "notifications.telegram.bot_token is required when Telegram is enabled")
		}
		if strings.TrimSpace(n.Telegram.ChatID) == "" {
			errs = append(errs, "notifications.telegram.chat_id is required when Telegram is enabled")
		}
	}
	if n.Ntfy.Enabled && strings.TrimSpace(n.Ntfy.Topic) == "" {
		errs = append(errs, "notifications.ntfy.topic is required when ntfy is enabled")
	}
	if u := strings.TrimSpace(n.Ntfy.ServerURL); u != "" && !validHTTPURL(u) {
		errs = append(errs, "notifications.ntfy.server_url must be an http or https URL")
	}
	if p := strings.TrimSpace(n.Ntfy.Priority); p != "" && !validNtfyPriority(p) {
		errs = append(errs, "notifications.ntfy.priority must be 1-5 or min, low, default, high, max")
	}
	if n.Webhook.Enabled && strings.TrimSpace(n.Webhook.URL) == "" {
		errs = append(errs, "notifications.webhook.url is required when the generic webhook is enabled")
	}
	if u := strings.TrimSpace(n.Webhook.URL); u != "" && !validHTTPURL(u) {
		errs = append(errs, "notifications.webhook.url must be an http or https URL")
	}
	if n.Slack.Enabled && strings.TrimSpace(n.Slack.WebhookURL) == "" {
		errs = append(errs, "notifications.slack.webhook_url is required when Slack is enabled")
	}
	if u := strings.TrimSpace(n.Slack.WebhookURL); u != "" && !validHTTPURL(u) {
		errs = append(errs, "notifications.slack.webhook_url must be an http or https URL")
	}
	if n.Email.Enabled {
		if strings.TrimSpace(n.Email.Host) == "" {
			errs = append(errs, "notifications.email.host is required when email is enabled")
		}
		if strings.TrimSpace(n.Email.From) == "" {
			errs = append(errs, "notifications.email.from is required when email is enabled")
		}
		if strings.TrimSpace(n.Email.To) == "" {
			errs = append(errs, "notifications.email.to is required when email is enabled")
		}
	}
	if n.Email.Port < 0 || n.Email.Port > 65535 {
		errs = append(errs, "notifications.email.port must be between 1 and 65535")
	}
	if n.Pushover.Enabled {
		if strings.TrimSpace(n.Pushover.APIToken) == "" {
			errs = append(errs, "notifications.pushover.api_token is required when Pushover is enabled")
		}
		if strings.TrimSpace(n.Pushover.UserKey) == "" {
			errs = append(errs, "notifications.pushover.user_key is required when Pushover is enabled")
		}
	}
	if p := strings.TrimSpace(n.Pushover.Priority); p != "" && !validPushoverPriority(p) {
		errs = append(errs, "notifications.pushover.priority must be -2, -1, 0, 1, or 2")
	}
	if n.Gotify.Enabled {
		if strings.TrimSpace(n.Gotify.ServerURL) == "" {
			errs = append(errs, "notifications.gotify.server_url is required when Gotify is enabled")
		}
		if strings.TrimSpace(n.Gotify.AppToken) == "" {
			errs = append(errs, "notifications.gotify.app_token is required when Gotify is enabled")
		}
	}
	if u := strings.TrimSpace(n.Gotify.ServerURL); u != "" && !validHTTPURL(u) {
		errs = append(errs, "notifications.gotify.server_url must be an http or https URL")
	}
	if n.Gotify.Priority != nil && (*n.Gotify.Priority < 0 || *n.Gotify.Priority > 10) {
		errs = append(errs, "notifications.gotify.priority must be between 0 and 10")
	}
	if n.Teams.Enabled && strings.TrimSpace(n.Teams.WebhookURL) == "" {
		errs = append(errs, "notifications.teams.webhook_url is required when Microsoft Teams is enabled")
	}
	if u := strings.TrimSpace(n.Teams.WebhookURL); u != "" && !validHTTPURL(u) {
		errs = append(errs, "notifications.teams.webhook_url must be an http or https URL")
	}
	return errs
}

func validPushoverPriority(p string) bool {
	switch strings.TrimSpace(p) {
	case "-2", "-1", "0", "1", "2":
		return true
	default:
		return false
	}
}

func validHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return u.Host != ""
}

func validNtfyPriority(p string) bool {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "1", "2", "3", "4", "5", "min", "low", "default", "high", "max":
		return true
	default:
		return false
	}
}

// IsMaskedOrEmpty reports whether a submitted secret should keep the stored value.
func IsMaskedOrEmpty(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" || v == MaskedSecret {
		return true
	}
	return strings.Trim(v, "*") == ""
}

// WantsClearSecret reports whether the caller asked to wipe a stored secret.
func WantsClearSecret(v string) bool {
	return strings.TrimSpace(v) == ClearSecret
}

// PrimaryIsAuto reports whether the primary WAN should follow Wi-Fi or Ethernet.
func (c Config) PrimaryIsAuto() bool {
	return strings.EqualFold(strings.TrimSpace(c.Interfaces.Primary.Name), "auto")
}

// BackupIsAuto reports whether the backup interface should be discovered.
func (c Config) BackupIsAuto() bool {
	return strings.EqualFold(strings.TrimSpace(c.Interfaces.Backup.Name), "auto")
}

// USBDetectEnabled reports whether missing/down backup links may be replaced
// by a detected USB tethering netdev.
func (c Config) USBDetectEnabled() bool {
	return c.BackupIsAuto() || c.AutoDetectUSB
}

// NormalizeCellularSaver fills omitted Cellular Saver defaults and keeps the
// legacy eco_standby bool aligned with cellular_saver.enabled.
func (c *Config) NormalizeCellularSaver() {
	if c.CellularSaver.Enabled != nil {
		c.EcoStandby = *c.CellularSaver.Enabled
	}
	c.CellularSaver.Enabled = BoolPtr(c.EcoStandby)
	if c.CellularSaver.Interfaces == nil {
		c.CellularSaver.Interfaces = []string{}
	}
	c.CellularSaver.Interfaces = uniqueNonEmpty(c.CellularSaver.Interfaces)
	if c.CellularSaver.IntervalSeconds <= 0 {
		secs := int(c.Probes.StandbyProbeInterval.Duration() / time.Second)
		if secs <= 0 {
			secs = 30
		}
		c.CellularSaver.IntervalSeconds = secs
	}
	c.Probes.StandbyProbeInterval = Duration(time.Duration(c.CellularSaver.IntervalSeconds) * time.Second)
}

// EcoInterval is the slow probe cadence used by Cellular Saver.
// The duration field wins so sub-second test intervals stay intact.
func (c Config) EcoInterval() time.Duration {
	if c.Probes.StandbyProbeInterval.Duration() > 0 {
		return c.Probes.StandbyProbeInterval.Duration()
	}
	if c.CellularSaver.IntervalSeconds > 0 {
		return time.Duration(c.CellularSaver.IntervalSeconds) * time.Second
	}
	return 30 * time.Second
}

// EcoIntervalSeconds reports the slow cadence in whole seconds.
func (c Config) EcoIntervalSeconds() int {
	secs := int(c.EcoInterval() / time.Second)
	if secs < 1 {
		if c.CellularSaver.IntervalSeconds > 0 {
			return c.CellularSaver.IntervalSeconds
		}
		return 1
	}
	return secs
}

// NormalizeLoadBalance fills omitted load-balancing defaults.
func (c *Config) NormalizeLoadBalance() {
	mode := strings.ToLower(strings.TrimSpace(c.LoadBalance.Mode))
	switch mode {
	case "", "off", "false", "disabled":
		c.LoadBalance.Mode = "off"
	case "auto":
		c.LoadBalance.Mode = "auto"
	case "on", "true", "enabled":
		c.LoadBalance.Mode = "on"
	default:
		c.LoadBalance.Mode = mode
	}
	if c.LoadBalance.OverflowMbps <= 0 {
		c.LoadBalance.OverflowMbps = 40
	}
	if c.LoadBalance.OverflowLatencyMs <= 0 {
		c.LoadBalance.OverflowLatencyMs = 80
	}
	if c.LoadBalance.CooldownSec <= 0 {
		c.LoadBalance.CooldownSec = 30
	}
	if c.LoadBalance.Weights == nil {
		c.LoadBalance.Weights = map[string]int{}
	}
	cleaned := map[string]int{}
	for name, weight := range c.LoadBalance.Weights {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if weight < 1 {
			weight = 1
		}
		cleaned[name] = weight
	}
	c.LoadBalance.Weights = cleaned
}

func validateLoadBalance(lb LoadBalanceConfig) []string {
	var errs []string
	switch strings.ToLower(strings.TrimSpace(lb.Mode)) {
	case "off", "auto", "on":
	default:
		errs = append(errs, "load_balance.mode must be off, auto, or on")
	}
	if lb.OverflowMbps <= 0 {
		errs = append(errs, "load_balance.overflow_mbps must be > 0")
	}
	if lb.OverflowLatencyMs <= 0 {
		errs = append(errs, "load_balance.overflow_latency_ms must be > 0")
	}
	if lb.CooldownSec < 1 || lb.CooldownSec > 3600 {
		errs = append(errs, "load_balance.cooldown_sec must be between 1 and 3600")
	}
	for name, weight := range lb.Weights {
		if strings.TrimSpace(name) == "" {
			errs = append(errs, "load_balance.weights keys must be interface names")
		}
		if weight < 1 {
			errs = append(errs, "load_balance.weights values must be >= 1")
		}
	}
	return errs
}

// NormalizeVPN fills the default VPN coexistence mode.
func (c *Config) NormalizeVPN() {
	mode := strings.ToLower(strings.TrimSpace(c.VPN.Mode))
	switch mode {
	case "", "auto":
		c.VPN.Mode = "auto"
	case "protect", "on", "true", "enabled":
		c.VPN.Mode = "protect"
	case "off", "false", "disabled":
		c.VPN.Mode = "off"
	default:
		c.VPN.Mode = mode
	}
}

func validVPNMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "auto", "protect", "off":
		return true
	default:
		return false
	}
}

// NormalizeConntrack fills the default NAT conntrack cleanup mode.
func (c *Config) NormalizeConntrack() {
	mode := strings.ToLower(strings.TrimSpace(c.Conntrack.Mode))
	switch mode {
	case "", "auto", "on", "true", "enabled":
		c.Conntrack.Mode = "auto"
	case "off", "false", "disabled":
		c.Conntrack.Mode = "off"
	default:
		c.Conntrack.Mode = mode
	}
}

func validConntrackMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "auto", "off":
		return true
	default:
		return false
	}
}

// ConntrackAuto reports whether targeted NAT cleanup runs after WAN failover.
func (c Config) ConntrackAuto() bool {
	return strings.EqualFold(strings.TrimSpace(c.Conntrack.Mode), "auto")
}

// NormalizeIPv6 fills the default dual-stack failover mode.
func (c *Config) NormalizeIPv6() {
	mode := strings.ToLower(strings.TrimSpace(c.IPv6.Mode))
	switch mode {
	case "", "auto", "on", "true", "enabled":
		c.IPv6.Mode = "auto"
	case "off", "false", "disabled":
		c.IPv6.Mode = "off"
	default:
		c.IPv6.Mode = mode
	}
}

func validIPv6Mode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "auto", "off":
		return true
	default:
		return false
	}
}

// IPv6Auto reports whether IPv6 default-route failover is enabled.
func (c Config) IPv6Auto() bool {
	return strings.EqualFold(strings.TrimSpace(c.IPv6.Mode), "auto")
}

// NormalizeRPFilter fills the default reverse-path filtering mode.
func (c *Config) NormalizeRPFilter() {
	mode := strings.ToLower(strings.TrimSpace(c.RPFilter.Mode))
	switch mode {
	case "", "auto", "on", "true", "enabled":
		c.RPFilter.Mode = "auto"
	case "off", "false", "disabled":
		c.RPFilter.Mode = "off"
	default:
		c.RPFilter.Mode = mode
	}
}

func validRPFilterMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "auto", "off":
		return true
	default:
		return false
	}
}

// RPFilterAuto reports whether strict rp_filter is loosened automatically.
func (c Config) RPFilterAuto() bool {
	return strings.EqualFold(strings.TrimSpace(c.RPFilter.Mode), "auto")
}

// NormalizeRecovery fills omitted USB / modem auto-recovery defaults.
func (c *Config) NormalizeRecovery() {
	if c.Recovery.Enabled == nil {
		c.Recovery.Enabled = BoolPtr(true)
	}
	if c.Recovery.After.Duration() <= 0 {
		c.Recovery.After = Duration(30 * time.Second)
	}
	if c.Recovery.Cooldown.Duration() <= 0 {
		c.Recovery.Cooldown = Duration(120 * time.Second)
	}
	if c.Recovery.MaxAttempts <= 0 {
		c.Recovery.MaxAttempts = 5
	}
	scope := strings.ToLower(strings.TrimSpace(c.Recovery.Scope))
	switch scope {
	case "", "usb":
		c.Recovery.Scope = "usb"
	case "all":
		c.Recovery.Scope = "all"
	default:
		c.Recovery.Scope = scope
	}
	if c.Recovery.Interfaces == nil {
		c.Recovery.Interfaces = []string{}
	}
	c.Recovery.Interfaces = uniqueNonEmpty(c.Recovery.Interfaces)
	c.Recovery.HookCommand = strings.TrimSpace(c.Recovery.HookCommand)
	if c.Recovery.HookTimeout.Duration() <= 0 {
		c.Recovery.HookTimeout = Duration(15 * time.Second)
	}
	if c.Recovery.BackoffCap.Duration() <= 0 {
		c.Recovery.BackoffCap = Duration(15 * time.Minute)
	}
	if c.Recovery.IntentWindow.Duration() <= 0 {
		c.Recovery.IntentWindow = Duration(60 * time.Second)
	}
}

func validateRecovery(r RecoveryConfig) []string {
	var errs []string
	if r.After.Duration() <= 0 {
		errs = append(errs, "recovery.after must be > 0")
	}
	if r.Cooldown.Duration() <= 0 {
		errs = append(errs, "recovery.cooldown must be > 0")
	}
	if r.MaxAttempts < 1 || r.MaxAttempts > 50 {
		errs = append(errs, "recovery.max_attempts must be between 1 and 50")
	}
	switch strings.ToLower(strings.TrimSpace(r.Scope)) {
	case "usb", "all":
	default:
		errs = append(errs, "recovery.scope must be usb or all")
	}
	if r.HookTimeout.Duration() <= 0 {
		errs = append(errs, "recovery.hook_timeout must be > 0")
	}
	if r.BackoffCap.Duration() <= 0 {
		errs = append(errs, "recovery.backoff_cap must be > 0")
	}
	if r.IntentWindow.Duration() <= 0 {
		errs = append(errs, "recovery.intent_window must be > 0")
	}
	return errs
}

// RecoveryEnabled reports whether automatic interface recovery is on.
func (c Config) RecoveryEnabled() bool {
	return c.Recovery.IsEnabled()
}

// ValidateRecoveryOnly checks recovery fields without requiring a full WAN config.
func (c Config) ValidateRecoveryOnly() error {
	cfg := c
	cfg.NormalizeRecovery()
	if errs := validateRecovery(cfg.Recovery); len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

// NormalizeDNS fills omitted DNS compatibility defaults and maps the legacy
// dns.enabled flag onto dns.mode when mode itself is omitted.
func (c *Config) NormalizeDNS() {
	mode := strings.ToLower(strings.TrimSpace(c.DNS.Mode))
	if mode == "" && c.DNS.Enabled != nil {
		if *c.DNS.Enabled {
			mode = DNSModeAuto
		} else {
			mode = DNSModeOff
		}
	}
	switch mode {
	case "", DNSModeAuto, "on", "true", "enabled":
		c.DNS.Mode = DNSModeAuto
	case DNSModeOff, "false", "disabled":
		c.DNS.Mode = DNSModeOff
	default:
		c.DNS.Mode = mode
	}
	cleaned := make([]string, 0, len(c.DNS.FallbackServers))
	seen := map[string]bool{}
	for _, raw := range c.DNS.FallbackServers {
		s := strings.TrimSpace(raw)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		cleaned = append(cleaned, s)
	}
	if len(cleaned) == 0 {
		cleaned = append([]string(nil), DefaultDNSFallbackServers...)
	}
	c.DNS.FallbackServers = cleaned
}

func validDNSMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case DNSModeAuto, DNSModeOff:
		return true
	default:
		return false
	}
}

func validateDNS(d DNSConfig) []string {
	var errs []string
	if !validDNSMode(d.Mode) {
		errs = append(errs, "dns.mode must be auto or off")
	}
	if len(d.FallbackServers) == 0 {
		errs = append(errs, "dns.fallback_servers must contain at least one IP address")
	}
	for _, s := range d.FallbackServers {
		if net.ParseIP(strings.TrimSpace(s)) == nil {
			errs = append(errs, fmt.Sprintf("dns.fallback_servers entry %q must be an IP address", s))
		}
	}
	return errs
}

// DNSAuto reports whether automatic DNS compatibility is enabled.
func (c Config) DNSAuto() bool {
	return strings.EqualFold(strings.TrimSpace(c.DNS.Mode), DNSModeAuto)
}

func uniqueNonEmpty(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}
