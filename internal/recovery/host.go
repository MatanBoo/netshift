package recovery

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/netmgr"
)

const dhcpTimeout = 4 * time.Second

// LiveHost inspects sysfs and performs bounce / DHCP / USB reset / hook actions.
type LiveHost struct {
	Detector Detector
	Manager  func(iface string) string
	LookPath func(string) (string, error)
	Run      func(ctx context.Context, name string, args ...string) error
	Sleep    func(time.Duration)
}

// NewLiveHost returns a host rooted at the running system.
func NewLiveHost() *LiveHost {
	h := &LiveHost{
		Detector: System(),
		LookPath: exec.LookPath,
		Sleep:    time.Sleep,
	}
	prepareLiveHost(h)
	return h
}

func (h *LiveHost) detector() Detector {
	if h == nil {
		return System()
	}
	return h.Detector.withDefaults()
}

// Inspect implements Host.
func (h *LiveHost) Inspect(iface string) LinkInfo {
	return h.detector().Inspect(iface)
}

func (h *LiveHost) sleep(d time.Duration) {
	if h != nil && h.Sleep != nil {
		h.Sleep(d)
		return
	}
	time.Sleep(d)
}

func (h *LiveHost) lookPath(name string) (string, error) {
	if h != nil && h.LookPath != nil {
		return h.LookPath(name)
	}
	return exec.LookPath(name)
}

func (h *LiveHost) run(ctx context.Context, name string, args ...string) error {
	if h != nil && h.Run != nil {
		return h.Run(ctx, name, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(buf.String())
		if msg != "" {
			return fmt.Errorf("%s %s: %v (%s)", name, strings.Join(args, " "), err, msg)
		}
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

// RenewDHCP triggers a non-blocking lease renew using the detected manager.
func (h *LiveHost) RenewDHCP(iface string) error {
	iface = strings.TrimSpace(iface)
	if iface == "" {
		return fmt.Errorf("interface is required")
	}
	manager := ""
	if h != nil && h.Manager != nil {
		manager = h.Manager(iface)
	}
	ctx, cancel := context.WithTimeout(context.Background(), dhcpTimeout)
	defer cancel()

	var lastErr error
	attempted := false
	try := func(bin string, args ...string) bool {
		if _, err := h.lookPath(bin); err != nil {
			return false
		}
		attempted = true
		if err := h.run(ctx, bin, args...); err != nil {
			lastErr = err
			return false
		}
		return true
	}

	switch manager {
	case netmgr.ManagerSystemdNetworkd:
		if try("networkctl", "renew", iface) {
			return nil
		}
	case netmgr.ManagerNetworkManager:
		if try("nmcli", "device", "reapply", iface) {
			return nil
		}
		if try("nmcli", "device", "connect", iface) {
			return nil
		}
	case netmgr.ManagerDHCPCD:
		if try("dhcpcd", "-n", iface) {
			return nil
		}
	}

	if try("networkctl", "renew", iface) {
		return nil
	}
	if try("nmcli", "device", "reapply", iface) {
		return nil
	}
	if try("dhcpcd", "-n", iface) {
		return nil
	}
	if try("dhclient", "-1", iface) {
		return nil
	}
	if lastErr != nil {
		return fmt.Errorf("dhcp renew on %s failed: %w", iface, lastErr)
	}
	if attempted {
		return fmt.Errorf("dhcp renew on %s failed", iface)
	}
	return fmt.Errorf("dhcp renew on %s failed: no DHCP client command is available", iface)
}

// RunHook executes the optional user recovery command with a strict timeout.
func (h *LiveHost) RunHook(command, iface string, attempt int, reason string, timeout time.Duration) error {
	command = strings.TrimSpace(command)
	if command == "" {
		return fmt.Errorf("recovery hook command is empty")
	}
	if timeout <= 0 {
		timeout = DefaultHookTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Env = append(os.Environ(),
		"NETSHIFT_IFACE="+iface,
		"NETSHIFT_ATTEMPT="+fmt.Sprintf("%d", attempt),
		"NETSHIFT_REASON="+reason,
	)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("recovery hook timed out after %s", timeout)
	}
	if err != nil {
		msg := strings.TrimSpace(buf.String())
		if msg != "" {
			return fmt.Errorf("recovery hook failed: %v (%s)", err, msg)
		}
		return fmt.Errorf("recovery hook failed: %w", err)
	}
	return nil
}

// PermissionHint explains USB reset failures without requiring extra privileges.
func PermissionHint(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "permission denied") || strings.Contains(msg, "operation not permitted") || strings.Contains(msg, "eperm") || strings.Contains(msg, "eacces") {
		return "USB reset needs write access to the USB device node or sysfs authorized flag. Soft bounce and DHCP renew still run. Keep the packaged systemd hardening; grant USB access only if you want step 2."
	}
	return ""
}
