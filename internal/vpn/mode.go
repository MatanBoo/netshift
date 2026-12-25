package vpn

import "strings"

const (
	ModeAuto    = "auto"
	ModeProtect = "protect"
	ModeOff     = "off"

	KindWireGuard = "wireguard"
	KindOpenVPN   = "openvpn"
	KindTailscale = "tailscale"
	KindTunnel    = "tunnel"

	PathFullTunnel = "full-tunnel"
	PathOverlay    = "overlay"

	ReasonProtect = "vpn_protect"

	TableMain      = 254
	TableTailscale = 52
	TableWireGuard = 51820
)

// NormalizeMode maps user input onto auto, protect, or off.
func NormalizeMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", ModeAuto:
		return ModeAuto
	case ModeProtect, "on", "true", "enabled":
		return ModeProtect
	case ModeOff, "false", "disabled":
		return ModeOff
	default:
		return strings.ToLower(strings.TrimSpace(mode))
	}
}

// ValidMode reports whether mode is auto, protect, or off.
func ValidMode(mode string) bool {
	switch NormalizeMode(mode) {
	case ModeAuto, ModeProtect, ModeOff:
		return true
	default:
		return false
	}
}

// ShouldPauseECMP reports whether load balancing must stay pinned to one WAN.
// auto pauses only for a full-tunnel VPN. protect pauses for any tunnel.
// off never pauses. Mesh-only Tailscale or ZeroTier does not pause auto.
func ShouldPauseECMP(mode string, snap Snapshot) bool {
	switch NormalizeMode(mode) {
	case ModeOff:
		return false
	case ModeProtect:
		return snap.AnyTunnel()
	default:
		return snap.FullTunnel
	}
}

// ShouldMigrateEndpoints reports whether /32 VPN server routes should follow
// the active WAN after failover.
func ShouldMigrateEndpoints(mode string, snap Snapshot) bool {
	if NormalizeMode(mode) == ModeOff {
		return false
	}
	return snap.AnyTunnel()
}
