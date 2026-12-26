package recovery

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"time"
)

// NMDeviceState returns the NetworkManager device state for iface, or empty
// when NM is not managing the host or nmcli is unavailable.
func NMDeviceState(iface string) string {
	iface = strings.TrimSpace(iface)
	if iface == "" {
		return ""
	}
	if _, err := exec.LookPath("nmcli"); err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "nmcli", "-g", "GENERAL.STATE", "device", "show", iface)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Run(); err != nil {
		return ""
	}
	raw := strings.ToLower(strings.TrimSpace(buf.String()))
	switch {
	case strings.Contains(raw, "unmanaged"):
		return "unmanaged"
	case strings.Contains(raw, "disconnected"):
		return "disconnected"
	case strings.Contains(raw, "connected"):
		return "connected"
	default:
		fields := strings.Fields(raw)
		if len(fields) == 0 {
			return ""
		}
		return fields[len(fields)-1]
	}
}
