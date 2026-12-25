package dns

import (
	"fmt"
	"os"
	"strings"
)

func (m *Manager) syncResolvConfLocked(req SyncRequest) error {
	current := parseNameservers(m.readResolvLocked())
	active := strings.TrimSpace(req.Active)

	if m.fallbackOn && m.hadOriginal {
		originalServers := parseNameservers(m.original)
		if m.probeAnyLocked(active, originalServers) {
			if err := m.restoreResolvConfLocked(); err != nil {
				return err
			}
			m.fallbackOn = false
			return nil
		}
	}

	if onlyLocalOrPrivate(current) {
		if m.probeAnyLocked(active, current) {
			m.fallbackOn = false
			return nil
		}
		// Local / LAN resolvers stay untouched unless they fail a probe on
		// the new WAN. An unreachable Pi-hole or stub listener may fall through.
	} else if containsPublicDNS(current) && m.probeAnyLocked(active, current) {
		if m.fallbackOn {
			if err := m.restoreResolvConfLocked(); err != nil {
				return err
			}
		}
		m.fallbackOn = false
		return nil
	} else if len(current) > 0 && !containsPublicDNS(current) && m.probeAnyLocked(active, current) {
		m.fallbackOn = false
		return nil
	}

	fallback := cleanServers(req.FallbackServers)
	if len(fallback) == 0 {
		fallback = []string{"1.1.1.1", "8.8.8.8", "9.9.9.9"}
	}
	if err := m.saveOriginalLocked(); err != nil {
		return err
	}
	if err := m.writeFallbackResolvLocked(fallback); err != nil {
		return err
	}
	m.fallbackOn = true
	return nil
}

func (m *Manager) saveOriginalLocked() error {
	if m.hadOriginal {
		return nil
	}
	if target, err := m.host.Readlink(m.host.ResolvPath); err == nil {
		m.originalLink = target
		m.hadOriginal = true
		if data, err := m.host.ReadFile(m.host.ResolvPath); err == nil {
			m.original = append([]byte(nil), data...)
		}
		return nil
	}
	data, err := m.host.ReadFile(m.host.ResolvPath)
	if err != nil {
		if os.IsNotExist(err) {
			m.original = nil
			m.hadOriginal = true
			return nil
		}
		return err
	}
	if strings.HasPrefix(string(data), managedHeader) {
		return nil
	}
	m.original = append([]byte(nil), data...)
	m.hadOriginal = true
	return nil
}

func (m *Manager) writeFallbackResolvLocked(servers []string) error {
	var b strings.Builder
	b.WriteString(managedHeader)
	for _, s := range servers {
		b.WriteString("nameserver ")
		b.WriteString(s)
		b.WriteByte('\n')
	}
	tmp := m.host.ResolvPath + ".netshift.tmp"
	if err := m.host.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return fmt.Errorf("write temp resolv.conf: %w", err)
	}
	if err := m.host.Rename(tmp, m.host.ResolvPath); err != nil {
		_ = m.host.Remove(tmp)
		return fmt.Errorf("replace resolv.conf: %w", err)
	}
	return nil
}

func (m *Manager) restoreResolvConfLocked() error {
	if !m.hadOriginal {
		return nil
	}
	if m.originalLink != "" {
		_ = m.host.Remove(m.host.ResolvPath)
		if err := os.Symlink(m.originalLink, m.host.ResolvPath); err != nil {
			return err
		}
		m.originalLink = ""
		m.original = nil
		m.hadOriginal = false
		return nil
	}
	if m.original == nil {
		m.hadOriginal = false
		return nil
	}
	tmp := m.host.ResolvPath + ".netshift.tmp"
	if err := m.host.WriteFile(tmp, m.original, 0o644); err != nil {
		return err
	}
	if err := m.host.Rename(tmp, m.host.ResolvPath); err != nil {
		_ = m.host.Remove(tmp)
		return err
	}
	m.original = nil
	m.hadOriginal = false
	return nil
}
