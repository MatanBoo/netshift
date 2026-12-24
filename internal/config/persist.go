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

	doc, root, err := parseConfigDoc(path, data)
	if err != nil {
		return err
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
	setMapNode(root, "notifications", notifyDoc.Content[0])
	return writeConfigDoc(path, doc)
}

// UpdateAutoDHCP writes auto_dhcp into an existing config file while preserving
// the rest of the document. Callers should treat permission errors as
// non-fatal when the process can keep the setting in memory.
func UpdateAutoDHCP(path string, enabled bool) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	doc, root, err := parseConfigDoc(path, data)
	if err != nil {
		return err
	}
	setMapBool(root, "auto_dhcp", enabled)
	out, err := yaml.Marshal(doc)
	if err != nil {
		return fmt.Errorf("encode config %s: %w", path, err)
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		return fmt.Errorf("write config %s: %w", path, err)
	}
	return nil
}

func parseConfigDoc(path string, data []byte) (*yaml.Node, *yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil, nil, fmt.Errorf("config %s is empty", path)
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("config %s is not a mapping", path)
	}
	return &doc, root, nil
}

func writeConfigDoc(path string, doc *yaml.Node) error {
	out, err := yaml.Marshal(doc)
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

func setMapBool(root *yaml.Node, key string, value bool) {
	val := "false"
	if value {
		val = "true"
	}
	setMapNode(root, key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: val})
}

func setMapNode(root *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			root.Content[i+1] = value
			return
		}
	}
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		value,
	)
}
