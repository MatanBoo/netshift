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
	AutoDHCP      *bool                `json:"auto_dhcp,omitempty"`
	EcoStandby    *bool                `json:"eco_standby,omitempty"`
	CellularSaver *CellularSaverState  `json:"cellular_saver,omitempty"`
	Notifications *NotificationsConfig `json:"notifications,omitempty"`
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
	return cfg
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
		Notifications: &n,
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
