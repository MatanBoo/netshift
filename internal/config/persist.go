package config

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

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

// UpdateDNS writes dns.mode and dns.fallback_servers into an existing config
// file while preserving unrelated keys, comments, ownership, and 0600-style
// permissions. Callers should treat permission errors as non-fatal.
func UpdateDNS(path string, dns DNSConfig) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("config path is empty")
	}
	cfg := Config{DNS: dns}
	cfg.NormalizeDNS()
	if errs := validateDNS(cfg.DNS); len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	doc, root, err := parseConfigDoc(path, data)
	if err != nil {
		return err
	}

	dnsNode := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	dnsNode.Content = append(dnsNode.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "mode"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: cfg.DNS.Mode},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "fallback_servers"},
		stringSliceNode(cfg.DNS.FallbackServers),
	)
	setMapNode(root, "dns", dnsNode)
	return writeConfigDoc(path, doc)
}

// UpdateConntrack writes conntrack.mode into an existing config file while
// preserving unrelated keys, comments, ownership, and 0600-style permissions.
func UpdateConntrack(path string, ct ConntrackConfig) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("config path is empty")
	}
	cfg := Config{Conntrack: ct}
	cfg.NormalizeConntrack()
	if !validConntrackMode(cfg.Conntrack.Mode) {
		return fmt.Errorf("conntrack.mode must be auto or off")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	doc, root, err := parseConfigDoc(path, data)
	if err != nil {
		return err
	}

	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	node.Content = append(node.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "mode"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: cfg.Conntrack.Mode},
	)
	setMapNode(root, "conntrack", node)
	return writeConfigDoc(path, doc)
}

// UpdateIPv6 writes ipv6.mode into an existing config file while preserving
// unrelated keys, comments, ownership, and 0600-style permissions.
func UpdateIPv6(path string, v6 IPv6Config) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("config path is empty")
	}
	cfg := Config{IPv6: v6}
	cfg.NormalizeIPv6()
	if !validIPv6Mode(cfg.IPv6.Mode) {
		return fmt.Errorf("ipv6.mode must be auto or off")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	doc, root, err := parseConfigDoc(path, data)
	if err != nil {
		return err
	}

	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	node.Content = append(node.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "mode"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: cfg.IPv6.Mode},
	)
	setMapNode(root, "ipv6", node)
	return writeConfigDoc(path, doc)
}

// UpdateRPFilter writes rp_filter.mode into an existing config file while
// preserving unrelated keys, comments, ownership, and 0600-style permissions.
func UpdateRPFilter(path string, rp RPFilterConfig) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("config path is empty")
	}
	cfg := Config{RPFilter: rp}
	cfg.NormalizeRPFilter()
	if !validRPFilterMode(cfg.RPFilter.Mode) {
		return fmt.Errorf("rp_filter.mode must be auto or off")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	doc, root, err := parseConfigDoc(path, data)
	if err != nil {
		return err
	}

	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	node.Content = append(node.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "mode"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: cfg.RPFilter.Mode},
	)
	setMapNode(root, "rp_filter", node)
	return writeConfigDoc(path, doc)
}

// UpdateRecovery writes the recovery block into an existing config file while
// preserving unrelated keys, comments, ownership, and 0600-style permissions.
func UpdateRecovery(path string, rec RecoveryConfig) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("config path is empty")
	}
	cfg := Config{Recovery: rec}
	cfg.NormalizeRecovery()
	if errs := validateRecovery(cfg.Recovery); len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	doc, root, err := parseConfigDoc(path, data)
	if err != nil {
		return err
	}

	enabled := "true"
	if !cfg.Recovery.IsEnabled() {
		enabled = "false"
	}
	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	node.Content = append(node.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "enabled"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: enabled},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "after"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: cfg.Recovery.After.String()},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "cooldown"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: cfg.Recovery.Cooldown.String()},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "max_attempts"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(cfg.Recovery.MaxAttempts)},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "scope"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: cfg.Recovery.Scope},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "hook_command"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: cfg.Recovery.HookCommand},
	)
	if len(cfg.Recovery.Interfaces) > 0 {
		node.Content = append(node.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "interfaces"},
			stringSliceNode(cfg.Recovery.Interfaces),
		)
	}
	setMapNode(root, "recovery", node)
	return writeConfigDoc(path, doc)
}

func stringSliceNode(values []string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, v := range values {
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v})
	}
	return n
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
	return writeConfigDoc(path, doc)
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

	perm := os.FileMode(0o600)
	uid, gid := -1, -1
	if st, err := os.Stat(path); err == nil {
		perm = st.Mode().Perm()
		// Keep webhook secrets unreadable to group and other users.
		perm &^= 0o077
		if perm == 0 {
			perm = 0o600
		}
		if sys, ok := st.Sys().(*syscall.Stat_t); ok {
			uid, gid = int(sys.Uid), int(sys.Gid)
		}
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
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if uid >= 0 {
		_ = os.Chown(tmpName, uid, gid)
	}
	if u, err := user.Lookup("netshift"); err == nil {
		if nuid, err := strconv.Atoi(u.Uid); err == nil {
			if ngid, err := strconv.Atoi(u.Gid); err == nil {
				_ = os.Chown(tmpName, nuid, ngid)
			}
		}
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
