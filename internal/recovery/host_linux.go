//go:build linux

package recovery

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

const usbdevfsResetIoctl = 0x5514

func prepareLiveHost(h *LiveHost) {
	if h == nil {
		return
	}
	h.Detector = AttachLiveAdmin(h.Detector)
	h.Detector.LookNM = NMDeviceState
}

// Bounce brings iface down, pauses briefly, then brings it back up.
func (h *LiveHost) Bounce(iface string, pause time.Duration) error {
	link, err := netlink.LinkByName(iface)
	if err != nil {
		return fmt.Errorf("lookup %s: %w", iface, err)
	}
	if err := netlink.LinkSetDown(link); err != nil {
		return fmt.Errorf("set %s down: %w", iface, err)
	}
	if pause <= 0 {
		pause = DefaultBouncePause
	}
	h.sleep(pause)
	link, err = netlink.LinkByName(iface)
	if err != nil {
		return fmt.Errorf("lookup %s after down: %w", iface, err)
	}
	if err := netlink.LinkSetUp(link); err != nil {
		return fmt.Errorf("set %s up: %w", iface, err)
	}
	return nil
}

// ResetUSB attempts a pure-Go USB device reset, then a sysfs authorized toggle.
func (h *LiveHost) ResetUSB(info LinkInfo) error {
	var errs []string
	if path := strings.TrimSpace(info.USBDevPath); path != "" {
		if err := usbdevfsReset(path); err == nil {
			return nil
		} else {
			errs = append(errs, err.Error())
			if hint := PermissionHint(err); hint != "" {
				errs = append(errs, hint)
			}
		}
	}
	if path := strings.TrimSpace(info.USBSysPath); path != "" {
		if err := toggleAuthorized(path); err == nil {
			return nil
		} else {
			errs = append(errs, err.Error())
			if hint := PermissionHint(err); hint != "" {
				errs = append(errs, hint)
			}
		}
	}
	if len(errs) == 0 {
		return fmt.Errorf("no USB device path for %s", info.Name)
	}
	return fmt.Errorf("%s", strings.Join(errs, "; "))
}

func usbdevfsReset(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	if err := unix.IoctlSetInt(int(f.Fd()), usbdevfsResetIoctl, 0); err != nil {
		return fmt.Errorf("USBDEVFS_RESET %s: %w", path, err)
	}
	return nil
}

func toggleAuthorized(usbPath string) error {
	auth := filepath.Join(usbPath, "authorized")
	if err := os.WriteFile(auth, []byte("0\n"), 0o644); err != nil {
		return fmt.Errorf("write %s=0: %w", auth, err)
	}
	time.Sleep(200 * time.Millisecond)
	if err := os.WriteFile(auth, []byte("1\n"), 0o644); err != nil {
		return fmt.Errorf("write %s=1: %w", auth, err)
	}
	return nil
}

// AttachLiveAdmin fills IFF_UP from netlink when the process can query links.
func AttachLiveAdmin(d Detector) Detector {
	d = d.withDefaults()
	d.AdminUp = func(iface string) (bool, bool, bool) {
		link, err := netlink.LinkByName(iface)
		if err != nil {
			return false, false, false
		}
		attrs := link.Attrs()
		adminUp := attrs.Flags&net.FlagUp != 0
		operUp := attrs.OperState == netlink.OperUp || attrs.OperState == netlink.OperUnknown
		return true, adminUp, operUp
	}
	return d
}
