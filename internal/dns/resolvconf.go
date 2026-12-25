package dns

import (
	"fmt"
	"os"
	"path/filepath"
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
	m.reloadOriginalFromBackupLocked()
	if m.hadOriginal {
		return nil
	}
	if target, err := m.host.Readlink(m.host.ResolvPath); err == nil {
		m.originalLink = target
		m.hadOriginal = true
		if data, err := m.host.ReadFile(m.host.ResolvPath); err == nil {
			m.original = append([]byte(nil), data...)
		}
		return m.persistOriginalBackupLocked("symlink")
	}
	data, err := m.host.ReadFile(m.host.ResolvPath)
	if err != nil {
		if os.IsNotExist(err) {
			m.original = nil
			m.originalLink = ""
			m.hadOriginal = true
			return m.persistOriginalBackupLocked("missing")
		}
		return err
	}
	if strings.HasPrefix(string(data), managedHeader) {
		return nil
	}
	m.original = append([]byte(nil), data...)
	m.originalLink = ""
	m.hadOriginal = true
	return m.persistOriginalBackupLocked("file")
}

func (m *Manager) writeFallbackResolvLocked(servers []string) error {
	var b strings.Builder
	b.WriteString(managedHeader)
	for _, s := range servers {
		b.WriteString("nameserver ")
		b.WriteString(s)
		b.WriteByte('\n')
	}
	if err := m.host.WriteFile(m.host.ResolvPath, []byte(b.String()), 0o644); err != nil {
		return err
	}
	return nil
}

func (m *Manager) restoreResolvConfLocked() error {
	m.reloadOriginalFromBackupLocked()
	if !m.hadOriginal {
		return nil
	}
	if m.originalLink != "" {
		if m.original != nil {
			if err := m.host.WriteFile(m.host.ResolvPath, m.original, 0o644); err != nil {
				return err
			}
		}
		m.originalLink = ""
		m.original = nil
		m.hadOriginal = false
		m.removeBackupLocked()
		return nil
	}
	if m.original == nil {
		if err := m.host.Remove(m.host.ResolvPath); err != nil && !os.IsNotExist(err) {
			return err
		}
		m.hadOriginal = false
		m.removeBackupLocked()
		return nil
	}
	if err := m.host.WriteFile(m.host.ResolvPath, m.original, 0o644); err != nil {
		return err
	}
	m.original = nil
	m.hadOriginal = false
	m.removeBackupLocked()
	return nil
}

func (m *Manager) backupPathLocked() string {
	if m.host.BackupPath != "" {
		return m.host.BackupPath
	}
	return backupPathFor(m.host.ResolvPath)
}

func (m *Manager) reloadOriginalFromBackupLocked() {
	if m.hadOriginal {
		return
	}
	data, err := m.host.ReadFile(m.host.ResolvPath)
	if err != nil || !strings.HasPrefix(string(data), managedHeader) {
		return
	}
	backup, err := m.host.ReadFile(m.backupPathLocked())
	if err != nil {
		return
	}
	kind, target, original, err := parseResolvBackup(backup)
	if err != nil {
		return
	}
	switch kind {
	case "missing":
		m.original = nil
		m.originalLink = ""
		m.hadOriginal = true
	case "symlink":
		m.originalLink = target
		m.original = original
		m.hadOriginal = true
	case "file":
		m.original = original
		m.originalLink = ""
		m.hadOriginal = true
	}
}

func (m *Manager) persistOriginalBackupLocked(kind string) error {
	path := m.backupPathLocked()
	if _, err := m.host.ReadFile(path); err == nil {
		return nil
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	payload := formatResolvBackup(kind, m.originalLink, m.original)
	return m.host.WriteFile(path, payload, 0o600)
}

func (m *Manager) removeBackupLocked() {
	_ = m.host.Remove(m.backupPathLocked())
}

func formatResolvBackup(kind, target string, original []byte) []byte {
	var b strings.Builder
	b.WriteString(backupMagic)
	b.WriteByte('\n')
	b.WriteString("kind=")
	b.WriteString(kind)
	b.WriteByte('\n')
	if kind == "symlink" {
		b.WriteString("target=")
		b.WriteString(target)
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	b.Write(original)
	return []byte(b.String())
}

func parseResolvBackup(data []byte) (kind, target string, original []byte, err error) {
	text := string(data)
	if !strings.HasPrefix(text, backupMagic+"\n") {
		return "", "", nil, fmt.Errorf("unrecognized resolv.conf backup")
	}
	rest := strings.TrimPrefix(text, backupMagic+"\n")
	header, payload, found := strings.Cut(rest, "\n\n")
	if !found {
		header = strings.TrimSuffix(rest, "\n")
		payload = ""
	}
	for _, line := range strings.Split(header, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return "", "", nil, fmt.Errorf("invalid resolv.conf backup header")
		}
		switch key {
		case "kind":
			kind = value
		case "target":
			target = value
		}
	}
	switch kind {
	case "missing":
		return kind, "", nil, nil
	case "symlink":
		if target == "" {
			return "", "", nil, fmt.Errorf("symlink backup missing target")
		}
		if payload == "" {
			return kind, target, nil, nil
		}
		return kind, target, []byte(payload), nil
	case "file":
		return kind, "", []byte(payload), nil
	default:
		return "", "", nil, fmt.Errorf("unknown resolv.conf backup kind %q", kind)
	}
}
