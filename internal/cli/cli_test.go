package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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

func TestSplitModeAndFlags(t *testing.T) {
	mode, flags := splitModeAndFlags([]string{"on", "--interval", "30s", "--interfaces", "usb0,usb1", "--json"})
	if mode != "on" {
		t.Fatalf("mode=%q", mode)
	}
	if len(flags) != 5 {
		t.Fatalf("flags=%v", flags)
	}

	mode, flags = splitModeAndFlags([]string{"--limit", "5GB", "off"})
	if mode != "off" {
		t.Fatalf("mode=%q", mode)
	}
	if len(flags) != 2 || flags[0] != "--limit" || flags[1] != "5GB" {
		t.Fatalf("flags=%v", flags)
	}
}

func TestCLIParsers(t *testing.T) {
	secs, err := parseIntervalSeconds("30s")
	if err != nil || secs != 30 {
		t.Fatalf("interval=%d err=%v", secs, err)
	}
	value, unit, err := parseLimitFlag("500MB")
	if err != nil || value != 500 || unit != "MB" {
		t.Fatalf("limit=%v %s err=%v", value, unit, err)
	}
	value, unit, err = parseLimitFlag("5GB")
	if err != nil || value != 5 || unit != "GB" {
		t.Fatalf("limit=%v %s err=%v", value, unit, err)
	}
	action, err := parseCapAction("pause")
	if err != nil || action != "pause_failover" {
		t.Fatalf("action=%s err=%v", action, err)
	}
	ms, err := parseLatencyMs("150ms")
	if err != nil || ms != 150 {
		t.Fatalf("latency=%v err=%v", ms, err)
	}
	dur, err := parseFlexibleDuration("15s")
	if err != nil || dur != 15*time.Second {
		t.Fatalf("duration=%s err=%v", dur, err)
	}
}

func TestCompletionScriptsCoverCurrentCLI(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		script, ok := completionScript(shell)
		if !ok {
			t.Fatalf("missing %s completion", shell)
		}
		needles := []string{"daemon", "status", "switch", "doctor", "rpfilter", "completion", "recovery", "trigger", "max-attempts", "support-bundle", "config"}
		if shell == "fish" {
			needles = append(needles, "-l config", "-l json", "-l after", "-l cooldown", "-l scope", "-l hook")
		} else {
			needles = append(needles, "--config", "--json", "--after", "--cooldown", "--scope", "--hook")
		}
		for _, needle := range needles {
			if !strings.Contains(script, needle) {
				t.Fatalf("%s completion missing %q", shell, needle)
			}
		}
	}
	if _, ok := completionScript("powershell"); ok {
		t.Fatal("unexpected completion for unknown shell")
	}
	if code := Run([]string{"completion"}); code != 2 {
		t.Fatalf("completion without shell exit=%d", code)
	}
	if code := Run([]string{"completion", "bash"}); code != 0 {
		t.Fatalf("completion bash exit=%d", code)
	}
}

func TestDoctorFailsWhenDaemonAndConfigAreMissing(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "missing.sock")
	cfg := filepath.Join(dir, "missing.yaml")
	if code := Run([]string{"doctor", "--socket", sock, "--config", cfg}); code == 0 {
		t.Fatal("doctor must exit non-zero when FAIL checks exist")
	}
	if code := Run([]string{"doctor", "--json", "--socket", sock, "--config", cfg}); code == 0 {
		t.Fatal("doctor --json must exit non-zero when FAIL checks exist")
	}
}
