package daemon

import (
	"github.com/MatanBoo/netshift/internal/config"
)

// preserveOmittedUISettings keeps live Web UI / CLI settings that the applied
// YAML document did not mention. Explicit keys in the new file still win.
func preserveOmittedUISettings(prev, next config.Config, yamlBytes []byte) config.Config {
	keys := config.YAMLKeySet(yamlBytes)
	if !config.YAMLHas(keys, "hooks") {
		next.Hooks = prev.Hooks
		next.NormalizeHooks()
	}
	if !config.YAMLHas(keys, "notifications") {
		next.Notifications = prev.Notifications.Clone()
		next.Notifications.Normalize()
	}
	if !config.YAMLHas(keys, "profile") {
		next.Profile = prev.Profile
	}
	if !config.YAMLHas(keys, "failover") {
		next.Failover = prev.Failover
	} else {
		if !config.YAMLHas(keys, "failover.packet_loss_threshold") {
			next.Failover.PacketLossThreshold = prev.Failover.PacketLossThreshold
		}
		if !config.YAMLHas(keys, "failover.latency_threshold") {
			next.Failover.LatencyThreshold = prev.Failover.LatencyThreshold
		}
		if !config.YAMLHas(keys, "failover.cooldown") {
			next.Failover.Cooldown = prev.Failover.Cooldown
		}
		if !config.YAMLHas(keys, "failover.recovery_window") {
			next.Failover.RecoveryWindow = prev.Failover.RecoveryWindow
		}
		if !config.YAMLHas(keys, "failover.min_samples") {
			next.Failover.MinSamples = prev.Failover.MinSamples
		}
	}
	if !config.YAMLHas(keys, "probes") {
		next.Probes = prev.Probes
	} else {
		if !config.YAMLHas(keys, "probes.interval") {
			next.Probes.Interval = prev.Probes.Interval
		}
		if !config.YAMLHas(keys, "probes.standby_probe_interval") {
			next.Probes.StandbyProbeInterval = prev.Probes.StandbyProbeInterval
		}
	}
	if !config.YAMLHas(keys, "auto_dhcp") {
		next.AutoDHCP = prev.AutoDHCP
	}
	if !config.YAMLHas(keys, "eco_standby") {
		next.EcoStandby = prev.EcoStandby
	}
	if !config.YAMLHas(keys, "cellular_saver") {
		next.CellularSaver = prev.CellularSaver
		next.EcoStandby = prev.EcoStandby
	}
	if !config.YAMLHas(keys, "dns") {
		next.DNS = prev.DNS
		next.NormalizeDNS()
	}
	if !config.YAMLHas(keys, "network_manager") {
		next.NetworkManager = prev.NetworkManager
		next.NormalizeNetworkManager()
	}
	if !config.YAMLHas(keys, "load_balance") {
		next.LoadBalance = prev.LoadBalance
		next.NormalizeLoadBalance()
	}
	if !config.YAMLHas(keys, "vpn") {
		next.VPN = prev.VPN
		next.NormalizeVPN()
	}
	if !config.YAMLHas(keys, "conntrack") {
		next.Conntrack = prev.Conntrack
		next.NormalizeConntrack()
	}
	if !config.YAMLHas(keys, "ipv6") {
		next.IPv6 = prev.IPv6
		next.NormalizeIPv6()
	}
	if !config.YAMLHas(keys, "rp_filter") {
		next.RPFilter = prev.RPFilter
		next.NormalizeRPFilter()
	}
	if !config.YAMLHas(keys, "recovery") {
		next.Recovery = prev.Recovery
		next.NormalizeRecovery()
	}
	if !config.YAMLHas(keys, "web.language") {
		next.Web.Language = prev.Web.Language
	}
	if !config.YAMLHas(keys, "web.trust_usb_tether") {
		next.Web.TrustUSBTether = prev.Web.TrustUSBTether
	}
	next.RefreshProfile()
	return next
}
