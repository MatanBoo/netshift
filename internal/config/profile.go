package config

import (
	"strings"
	"time"
)

const (
	ProfileBalanced = "balanced"
	ProfileGaming   = "gaming"
	ProfileServer   = "server"
	ProfileCustom   = "custom"

	NetworkManagerAuto     = "auto"
	NetworkManagerEnabled  = "enabled"
	NetworkManagerDisabled = "disabled"
)

// ProfilePreset is a named failover / probe policy.
type ProfilePreset struct {
	Name                string
	LatencyThreshold    time.Duration
	PacketLossThreshold float64
	ProbeInterval       time.Duration
	Cooldown            time.Duration
	RecoveryWindow      time.Duration
}

// BuiltinProfiles returns the three named presets. custom is derived, not stored here.
func BuiltinProfiles() []ProfilePreset {
	return []ProfilePreset{
		{
			Name:                ProfileBalanced,
			LatencyThreshold:    150 * time.Millisecond,
			PacketLossThreshold: 20,
			ProbeInterval:       2 * time.Second,
			Cooldown:            30 * time.Second,
			RecoveryWindow:      60 * time.Second,
		},
		{
			Name:                ProfileGaming,
			LatencyThreshold:    80 * time.Millisecond,
			PacketLossThreshold: 2,
			ProbeInterval:       1 * time.Second,
			Cooldown:            8 * time.Second,
			RecoveryWindow:      45 * time.Second,
		},
		{
			Name:                ProfileServer,
			LatencyThreshold:    150 * time.Millisecond,
			PacketLossThreshold: 5,
			ProbeInterval:       2 * time.Second,
			Cooldown:            25 * time.Second,
			RecoveryWindow:      60 * time.Second,
		},
	}
}

// LookupProfile returns a named preset. custom is not a preset.
func LookupProfile(name string) (ProfilePreset, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, p := range BuiltinProfiles() {
		if p.Name == name {
			return p, true
		}
	}
	return ProfilePreset{}, false
}

// ValidConfigProfile reports whether name may appear in config.yaml.
func ValidConfigProfile(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", ProfileBalanced, ProfileGaming, ProfileServer:
		return true
	default:
		return false
	}
}

// ValidNetworkManagerMode reports whether mode is auto, enabled, or disabled.
func ValidNetworkManagerMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", NetworkManagerAuto, NetworkManagerEnabled, NetworkManagerDisabled:
		return true
	default:
		return false
	}
}

// NormalizeNetworkManager fills the default auto mode.
func (c *Config) NormalizeNetworkManager() {
	mode := strings.ToLower(strings.TrimSpace(c.NetworkManager))
	if mode == "" {
		mode = NetworkManagerAuto
	}
	c.NetworkManager = mode
}

// ApplyProfile overlays a named preset onto the live threshold knobs.
// Cellular Saver, probe timeout (unless it would exceed the new interval),
// and every other setting stay unchanged.
func (c *Config) ApplyProfile(name string) bool {
	preset, ok := LookupProfile(name)
	if !ok {
		return false
	}
	c.Profile = preset.Name
	c.Failover.LatencyThreshold = Duration(preset.LatencyThreshold)
	c.Failover.PacketLossThreshold = preset.PacketLossThreshold
	c.Probes.Interval = Duration(preset.ProbeInterval)
	c.Failover.Cooldown = Duration(preset.Cooldown)
	c.Failover.RecoveryWindow = Duration(preset.RecoveryWindow)
	if c.Probes.Timeout.Duration() > c.Probes.Interval.Duration() {
		c.Probes.Timeout = c.Probes.Interval
	}
	return true
}

// DetectProfile returns the matching preset name, or custom.
func (c Config) DetectProfile() string {
	for _, p := range BuiltinProfiles() {
		if profileMatches(c, p) {
			return p.Name
		}
	}
	return ProfileCustom
}

// NormalizeProfile applies a named YAML profile, then records custom when
// the live knobs no longer match any preset. An omitted profile keeps
// existing threshold values so older configs behave identically.
func (c *Config) NormalizeProfile() {
	name := strings.ToLower(strings.TrimSpace(c.Profile))
	if name == "" {
		c.Profile = c.DetectProfile()
		return
	}
	if _, ok := LookupProfile(name); ok {
		c.ApplyProfile(name)
		return
	}
	c.Profile = name
}

func profileMatches(c Config, p ProfilePreset) bool {
	return c.Failover.LatencyThreshold.Duration() == p.LatencyThreshold &&
		c.Failover.PacketLossThreshold == p.PacketLossThreshold &&
		c.Probes.Interval.Duration() == p.ProbeInterval &&
		c.Failover.Cooldown.Duration() == p.Cooldown &&
		c.Failover.RecoveryWindow.Duration() == p.RecoveryWindow
}

// RefreshProfile sets Profile from the live knobs without changing them.
func (c *Config) RefreshProfile() {
	c.Profile = c.DetectProfile()
}
