package config

import "testing"

func TestYAMLKeySetDetectsNestedKeys(t *testing.T) {
	keys := YAMLKeySet([]byte("interfaces:\n  primary:\n    name: eth0\nweb:\n  language: he\nhooks:\n  on_failover: /bin/true\n"))
	for _, path := range []string{"interfaces", "interfaces.primary", "interfaces.primary.name", "web", "web.language", "hooks", "hooks.on_failover"} {
		if !keys[path] {
			t.Fatalf("missing %s in %v", path, keys)
		}
	}
	if keys["notifications"] || keys["profile"] {
		t.Fatalf("unexpected keys: %v", keys)
	}
}
