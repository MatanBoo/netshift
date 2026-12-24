package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// SaveNotifications updates only the notifications block in an existing config
// file, preserving unrelated keys and comments where the YAML node tree allows.
func SaveNotifications(path string, n NotificationsConfig) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("config path is empty")
	}
	n = n.Clone()
	n.Normalize()

	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("parse config %s: %w", path, err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return fmt.Errorf("config %s is not a YAML document", path)
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return fmt.Errorf("config %s must be a YAML mapping", path)
	}

	encoded, err := yaml.Marshal(n)
	if err != nil {
		return err
	}
	var notifyDoc yaml.Node
	if err := yaml.Unmarshal(encoded, &notifyDoc); err != nil {
		return err
	}
	if notifyDoc.Kind != yaml.DocumentNode || len(notifyDoc.Content) == 0 {
		return fmt.Errorf("failed to encode notifications")
	}
	value := notifyDoc.Content[0]

	replaced := false
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "notifications" {
			root.Content[i+1] = value
			replaced = true
			break
		}
	}
	if !replaced {
		root.Content = append(root.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "notifications"},
			value,
		)
	}

	out, err := yaml.Marshal(&doc)
	if err != nil {
		return err
	}

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".netshift-config-*.yaml")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := tmp.Write(out); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
