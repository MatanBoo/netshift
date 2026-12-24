package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// UpdateAutoDHCP writes auto_dhcp into an existing config file while preserving
// the rest of the document. Callers should treat permission errors as
// non-fatal when the process can keep the setting in memory.
func UpdateAutoDHCP(path string, enabled bool) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("parse config %s: %w", path, err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return fmt.Errorf("config %s is empty", path)
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return fmt.Errorf("config %s is not a mapping", path)
	}
	setMapBool(root, "auto_dhcp", enabled)
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return fmt.Errorf("encode config %s: %w", path, err)
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		return fmt.Errorf("write config %s: %w", path, err)
	}
	return nil
}

func setMapBool(root *yaml.Node, key string, value bool) {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			root.Content[i+1].Kind = yaml.ScalarNode
			root.Content[i+1].Tag = "!!bool"
			if value {
				root.Content[i+1].Value = "true"
			} else {
				root.Content[i+1].Value = "false"
			}
			return
		}
	}
	keyNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
	valNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool"}
	if value {
		valNode.Value = "true"
	} else {
		valNode.Value = "false"
	}
	root.Content = append(root.Content, keyNode, valNode)
}
