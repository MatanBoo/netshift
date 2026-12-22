package cli

import "testing"

func TestSplitTargetAndFlags(t *testing.T) {
	target, flags := splitTargetAndFlags([]string{"backup", "--socket", "/tmp/n.sock", "--config", "/tmp/c.yaml"})
	if target != "backup" {
		t.Fatalf("target=%q", target)
	}
	if len(flags) != 4 {
		t.Fatalf("flags=%v", flags)
	}

	target, flags = splitTargetAndFlags([]string{"--socket", "/tmp/n.sock", "primary"})
	if target != "primary" {
		t.Fatalf("target=%q", target)
	}
	if len(flags) != 2 || flags[0] != "--socket" {
		t.Fatalf("flags=%v", flags)
	}
}
