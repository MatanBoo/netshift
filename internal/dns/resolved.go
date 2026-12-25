package dns

import (
	"fmt"
	"net"
	"strings"
)

func (m *Manager) syncResolvedLocked(req SyncRequest) error {
	active := strings.TrimSpace(req.Active)
	if active == "" {
		return fmt.Errorf("active WAN is required")
	}
	if m.isVPNLocked(active) {
		return fmt.Errorf("refusing to change DNS on VPN interface %s", active)
	}

	wans := uniqueWANNames(req.WANs, active, m.isVPNLocked)
	for _, iface := range wans {
		want := "false"
		if iface == active {
			want = "true"
		}
		if _, err := m.host.Run("resolvectl", "default-route", iface, want); err != nil {
			return err
		}
		m.appliedWANs[iface] = true
	}

	if m.fallbackIfaces[active] {
		original := m.originalDNS[active]
		if len(original) > 0 && m.probeAnyLocked(active, original) {
			args := append([]string{"dns", active}, original...)
			if _, err := m.host.Run("resolvectl", args...); err != nil {
				return err
			}
			delete(m.fallbackIfaces, active)
		}
	} else {
		servers := m.resolvedServersLocked(active)
		needFallback := len(servers) == 0 || !m.probeAnyLocked(active, servers)
		if needFallback {
			if !m.originalDNSSaved[active] {
				m.originalDNS[active] = append([]string(nil), servers...)
				m.originalDNSSaved[active] = true
			}
			fallback := cleanServers(req.FallbackServers)
			if len(fallback) == 0 {
				fallback = []string{"1.1.1.1", "8.8.8.8", "9.9.9.9"}
			}
			args := append([]string{"dns", active}, fallback...)
			if _, err := m.host.Run("resolvectl", args...); err != nil {
				return err
			}
			m.appliedWANs[active] = true
			m.fallbackIfaces[active] = true
		}
	}

	m.fallbackOn = len(m.fallbackIfaces) > 0

	if _, err := m.host.Run("resolvectl", "flush-caches"); err != nil {
		return err
	}
	return nil
}

func (m *Manager) resolvedServersLocked(iface string) []string {
	iface = strings.TrimSpace(iface)
	if iface == "" {
		return parseResolvectlDNS("")
	}
	out, err := m.host.Run("resolvectl", "dns", iface)
	if err != nil {
		return nil
	}
	return parseResolvectlDNS(out)
}

func parseResolvectlDNS(out string) []string {
	seen := map[string]bool{}
	var servers []string
	for _, field := range strings.Fields(out) {
		field = strings.Trim(field, "[](),")
		if net.ParseIP(field) == nil || seen[field] {
			continue
		}
		seen[field] = true
		servers = append(servers, field)
	}
	return servers
}

func uniqueWANNames(wans []string, active string, isVPN func(string) bool) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(wans)+1)
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			return
		}
		if isVPN != nil && isVPN(name) {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	add(active)
	for _, name := range wans {
		add(name)
	}
	return out
}
