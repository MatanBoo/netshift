package config

import (
	"strings"

	"gopkg.in/yaml.v3"
)

// YAMLKeySet returns dotted keys present in a YAML document, such as
// "hooks" and "web.language". Invalid YAML yields an empty set.
func YAMLKeySet(data []byte) map[string]bool {
	out := map[string]bool{}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return out
	}
	root := &doc
	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		root = doc.Content[0]
	}
	collectYAMLKeys(root, "", out)
	return out
}

func collectYAMLKeys(n *yaml.Node, prefix string, out map[string]bool) {
	if n == nil || n.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		key := strings.TrimSpace(n.Content[i].Value)
		if key == "" {
			continue
		}
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		out[path] = true
		collectYAMLKeys(n.Content[i+1], path, out)
	}
}

// YAMLHas reports whether path is present in keys.
func YAMLHas(keys map[string]bool, path string) bool {
	return keys[path]
}
