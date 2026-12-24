package hooks

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRunCapturesEnvAndOutput(t *testing.T) {
	res := Run(context.Background(), `printf '%s %s %s' "$NETSHIFT_EVENT" "$NETSHIFT_FROM" "$NETSHIFT_TO"`, Event{
		Name: "failover", From: "eth0", To: "usb0", Reason: "link down", Active: "usb0",
	}, 2*time.Second)
	if res.ExitCode != 0 {
		t.Fatalf("exit=%d err=%s out=%s", res.ExitCode, res.Error, res.Output)
	}
	if res.Output != "failover eth0 usb0" {
		t.Fatalf("output=%q", res.Output)
	}
}

func TestRunTimeout(t *testing.T) {
	res := Run(context.Background(), "sleep 2", Event{Name: "test"}, 50*time.Millisecond)
	if !res.TimedOut {
		t.Fatalf("expected timeout, got %+v", res)
	}
}

func TestRunEmpty(t *testing.T) {
	res := Run(context.Background(), "  ", Event{Name: "failover"}, time.Second)
	if res.ExitCode != -1 || !strings.Contains(res.Error, "empty") {
		t.Fatalf("got %+v", res)
	}
}
