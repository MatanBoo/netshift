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

const pendingApplyFile = "pending-apply.json"

// PendingApply is the durable snapshot for a safe config apply that still
// needs confirmation. It survives daemon reload and unclean restart.
type PendingApply struct {
	Pending        bool      `json:"pending"`
	Deadline       time.Time `json:"deadline"`
	TimeoutSeconds int       `json:"timeout_seconds"`
	ConfigPath     string    `json:"config_path"`
	PreviousYAML   string    `json:"previous_yaml"`
	AppliedYAML    string    `json:"applied_yaml"`
	PreviousState  string    `json:"previous_state,omitempty"`
	AppliedAt      time.Time `json:"applied_at"`
}

// PendingApplyPath returns the pending-apply file next to state.json.
func PendingApplyPath(stateFile string) string {
	stateFile = strings.TrimSpace(stateFile)
	if stateFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(stateFile), pendingApplyFile)
}

// LoadPendingApply reads a pending safe-apply snapshot. A missing file is not an error.
func LoadPendingApply(path string) (PendingApply, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return PendingApply{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return PendingApply{}, nil
		}
		return PendingApply{}, fmt.Errorf("read pending apply %s: %w", path, err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return PendingApply{}, nil
	}
	var pending PendingApply
	if err := json.Unmarshal(data, &pending); err != nil {
		return PendingApply{}, fmt.Errorf("parse pending apply %s: %w", path, err)
	}
	return pending, nil
}

// SavePendingApply writes the pending snapshot atomically with 0600 permissions.
func SavePendingApply(path string, pending PendingApply) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(pending, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".netshift-pending-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// ClearPendingApply removes a pending snapshot if it exists.
func ClearPendingApply(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	err := os.Remove(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
