package config

import (
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	DefaultPath          = "/etc/netshift/config.yaml"
	DefaultSocket        = "/run/netshift/netshift.sock"
	DefaultHistoryPath   = "/var/lib/netshift/history.jsonl"
	DefaultActiveMetric  = 100
	DefaultStandbyMetric = 500
	DefaultWebListen     = "127.0.0.1:8080"
)

type Config struct {
	Interfaces    InterfacesConfig `yaml:"interfaces"`
	Probes        ProbesConfig     `yaml:"probes"`
	Failover      FailoverConfig   `yaml:"failover"`
	Routing       RoutingConfig    `yaml:"routing"`
	API           APIConfig        `yaml:"api"`
	Web           WebConfig        `yaml:"web"`
	History       HistoryConfig    `yaml:"history"`
	Hooks         HooksConfig      `yaml:"hooks"`
	Log           LogConfig        `yaml:"log"`
	AutoDHCP      bool             `yaml:"auto_dhcp"`
	AutoDetectUSB bool             `yaml:"auto_detect_usb"`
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
	Targets  []string `yaml:"targets"`
	Interval Duration `yaml:"interval"`
	Timeout  Duration `yaml:"timeout"`
	Methods  []string `yaml:"methods"`
	TCPPorts []int    `yaml:"tcp_ports"`
	Window   Duration `yaml:"window"`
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

func Defaults() Config {
	return Config{
		Interfaces: InterfacesConfig{
			Primary: InterfaceConfig{Name: "eth0"},
			Backup:  InterfaceConfig{Name: "usb0"},
		},
		Probes: ProbesConfig{
			Targets:  []string{"1.1.1.1", "8.8.8.8", "9.9.9.9"},
			Interval: Duration(2 * time.Second),
			Timeout:  Duration(1 * time.Second),
			Methods:  []string{"tcp", "icmp"},
			TCPPorts: []int{443, 53},
			Window:   Duration(30 * time.Second),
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
		Log: LogConfig{
			Level: "info",
		},
		AutoDHCP:      true,
		AutoDetectUSB: true,
	}
}

func Load(path string) (Config, error) {
	cfg := Defaults()
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config %s: %w", path, err)
	}
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}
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

// BackupIsAuto reports whether the backup interface should be discovered.
func (c Config) BackupIsAuto() bool {
	return strings.EqualFold(strings.TrimSpace(c.Interfaces.Backup.Name), "auto")
}

// USBDetectEnabled reports whether missing/down backup links may be replaced
// by a detected USB tethering netdev.
func (c Config) USBDetectEnabled() bool {
	return c.BackupIsAuto() || c.AutoDetectUSB
}
