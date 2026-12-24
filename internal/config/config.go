package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	DefaultPath          = "/etc/netshift/config.yaml"
	DefaultSocket        = "/run/netshift/netshift.sock"
	DefaultHistoryPath   = "/var/lib/netshift/history.jsonl"
	DefaultStatePath     = "/var/lib/netshift/state.json"
	DefaultMetricsPath   = "/var/lib/netshift/metrics.json"
	DefaultActiveMetric  = 100
	DefaultStandbyMetric = 500
	DefaultWebListen     = "127.0.0.1:8080"
	DefaultNtfyServer    = "https://ntfy.sh"
	MaskedSecret         = "********"
	ClearSecret          = "__clear__"
)

type Config struct {
	Interfaces    InterfacesConfig    `yaml:"interfaces"`
	Probes        ProbesConfig        `yaml:"probes"`
	Failover      FailoverConfig      `yaml:"failover"`
	Routing       RoutingConfig       `yaml:"routing"`
	API           APIConfig           `yaml:"api"`
	Web           WebConfig           `yaml:"web"`
	History       HistoryConfig       `yaml:"history"`
	Hooks         HooksConfig         `yaml:"hooks"`
	Notifications NotificationsConfig `yaml:"notifications"`
	Log           LogConfig           `yaml:"log"`
	AutoDHCP      bool                `yaml:"auto_dhcp"`
	AutoDetectUSB bool                `yaml:"auto_detect_usb"`
	EcoStandby    bool                `yaml:"eco_standby"`
	CellularSaver CellularSaverConfig `yaml:"cellular_saver"`
	StateFile     string              `yaml:"state_file"`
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
	Primary InterfaceConfig `yaml:"primary"`
	Backup  InterfaceConfig `yaml:"backup"`
}

type InterfaceConfig struct {
	Name    string `yaml:"name"`
	Gateway string `yaml:"gateway"`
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
	Enabled  bool   `yaml:"enabled"`
	Listen   string `yaml:"listen"`
	Password string `yaml:"password"`
	Token    string `yaml:"token"`
}

func (w WebConfig) AuthRequired() bool {
	return strings.TrimSpace(w.Password) != "" || strings.TrimSpace(w.Token) != ""
}

type HistoryConfig struct {
	Size int    `yaml:"size"`
	Path string `yaml:"path"`
}

type HooksConfig struct {
	OnSwitch        string   `yaml:"on_switch"`
	OnSwitchTimeout Duration `yaml:"on_switch_timeout"`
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
	return n.Discord.Enabled || n.Telegram.Enabled || n.Ntfy.Enabled || n.Webhook.Enabled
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
			OnSwitchTimeout: Duration(10 * time.Second),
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
		StateFile: DefaultStatePath,
	}
	cfg.Notifications.Normalize()
	cfg.NormalizeCellularSaver()
	return cfg
}

func Load(path string) (Config, error) {
	cfg := Defaults()
	// Leave master unset so an omitted notifications.enabled key can turn on
	// automatically when a channel is already enabled in the file.
	cfg.Notifications.Enabled = nil
	// Leave nested enabled unset so an omitted cellular_saver.enabled key
	// follows the legacy eco_standby bool.
	cfg.CellularSaver.Enabled = nil
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config %s: %w", path, err)
	}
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
	if strings.EqualFold(primary, "auto") {
		errs = append(errs, "interfaces.primary.name cannot be \"auto\"")
	}
	if backup == "" {
		errs = append(errs, "interfaces.backup.name is required")
	}
	if primary != "" && primary == backup {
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

	if c.History.Size < 1 {
		errs = append(errs, "history.size must be >= 1")
	}
	if c.Hooks.OnSwitchTimeout.Duration() <= 0 {
		errs = append(errs, "hooks.on_switch_timeout must be > 0")
	}

	switch strings.ToLower(c.Log.Level) {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, "log.level must be debug, info, warn, or error")
	}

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
	return c.Interfaces.Primary.Name, c.Interfaces.Backup.Name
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
	return errs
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
