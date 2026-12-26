package recovery

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Detector inspects sysfs (and optional live helpers) for USB / modem intent.
type Detector struct {
	SysRoot  string
	DevRoot  string
	ReadFile func(string) ([]byte, error)
	ReadDir  func(string) ([]os.DirEntry, error)
	Readlink func(string) (string, error)
	Stat     func(string) (os.FileInfo, error)
	LookNM   func(iface string) string
	AdminUp  func(iface string) (exists bool, adminUp bool, operUp bool)
}

// System returns a detector rooted at the live host.
func System() Detector {
	return Detector{
		SysRoot:  "/sys",
		DevRoot:  "/dev",
		ReadFile: os.ReadFile,
		ReadDir:  os.ReadDir,
		Readlink: os.Readlink,
		Stat:     os.Stat,
	}
}

func (d Detector) withDefaults() Detector {
	if strings.TrimSpace(d.SysRoot) == "" {
		d.SysRoot = "/sys"
	}
	if strings.TrimSpace(d.DevRoot) == "" {
		d.DevRoot = "/dev"
	}
	if d.ReadFile == nil {
		d.ReadFile = os.ReadFile
	}
	if d.ReadDir == nil {
		d.ReadDir = os.ReadDir
	}
	if d.Readlink == nil {
		d.Readlink = os.Readlink
	}
	if d.Stat == nil {
		d.Stat = os.Stat
	}
	return d
}

// MatchesUSBName reports interface names commonly used by USB tethers and modems.
func MatchesUSBName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, prefix := range []string{"usb", "wwan", "wwp", "rndis", "enx"} {
		if strings.HasPrefix(n, prefix) {
			return true
		}
	}
	return false
}

// Inspect returns the current link view for iface.
func (d Detector) Inspect(iface string) LinkInfo {
	d = d.withDefaults()
	info := LinkInfo{Name: iface}
	iface = strings.TrimSpace(iface)
	if iface == "" {
		return info
	}
	netDir := filepath.Join(d.SysRoot, "class", "net", iface)
	if _, err := d.Stat(netDir); err != nil {
		if d.AdminUp != nil {
			exists, adminUp, operUp := d.AdminUp(iface)
			info.Exists = exists
			info.AdminUp = adminUp
			info.OperUp = operUp
		}
		return info
	}
	info.Exists = true
	info.AdminUp = d.sysfsAdminUp(netDir)
	info.Carrier = d.sysfsCarrier(netDir)
	info.OperUp = d.sysfsOperUp(netDir)
	if d.AdminUp != nil {
		exists, adminUp, operUp := d.AdminUp(iface)
		if exists {
			info.Exists = true
			info.AdminUp = adminUp
			if operUp {
				info.OperUp = true
			}
		}
	}
	info.USB, info.USBAttached, info.USBSysPath, info.USBDevPath = d.usbInfo(iface, netDir)
	info.Tethered = info.USB || MatchesUSBName(iface)
	info.SoftBlocked = d.softBlocked(iface, netDir)
	if d.LookNM != nil {
		info.NMState = d.LookNM(iface)
	}
	return info
}

func (d Detector) sysfsAdminUp(netDir string) bool {
	data, err := d.ReadFile(filepath.Join(netDir, "flags"))
	if err != nil {
		return d.sysfsOperUp(netDir)
	}
	raw := strings.TrimSpace(string(data))
	raw = strings.TrimPrefix(strings.ToLower(raw), "0x")
	flags, err := strconv.ParseUint(raw, 16, 64)
	if err != nil {
		return d.sysfsOperUp(netDir)
	}
	return flags&0x1 != 0
}

func (d Detector) sysfsCarrier(netDir string) bool {
	data, err := d.ReadFile(filepath.Join(netDir, "carrier"))
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(data)) == "1"
}

func (d Detector) sysfsOperUp(netDir string) bool {
	data, err := d.ReadFile(filepath.Join(netDir, "operstate"))
	if err != nil {
		return false
	}
	state := strings.ToLower(strings.TrimSpace(string(data)))
	return state == "up" || state == "unknown"
}

func (d Detector) usbInfo(iface, netDir string) (usb bool, attached bool, sysPath string, devPath string) {
	deviceLink := filepath.Join(netDir, "device")
	target, err := d.Readlink(deviceLink)
	if err != nil {
		if MatchesUSBName(iface) {
			return true, false, "", ""
		}
		return false, false, "", ""
	}
	resolved := target
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(netDir, target)
	}
	resolved = filepath.Clean(resolved)
	usbPath, ok := d.walkUSB(resolved)
	if !ok {
		if MatchesUSBName(iface) {
			return true, d.devicePresent(resolved), resolved, ""
		}
		return false, false, "", ""
	}
	attached = d.devicePresent(usbPath)
	devPath = d.usbDevNode(usbPath)
	return true, attached, usbPath, devPath
}

func (d Detector) walkUSB(start string) (string, bool) {
	cur := start
	for i := 0; i < 12; i++ {
		if cur == "" || cur == "/" || cur == "." {
			return "", false
		}
		if d.isUSBDevice(cur) {
			return cur, true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false
		}
		cur = parent
	}
	return "", false
}

func (d Detector) isUSBDevice(path string) bool {
	sub, err := d.Readlink(filepath.Join(path, "subsystem"))
	if err == nil && filepath.Base(sub) == "usb" {
		if _, err := d.ReadFile(filepath.Join(path, "busnum")); err == nil {
			return true
		}
		if _, err := d.ReadFile(filepath.Join(path, "idVendor")); err == nil {
			return true
		}
	}
	if _, err := d.ReadFile(filepath.Join(path, "busnum")); err == nil {
		if _, err := d.ReadFile(filepath.Join(path, "devnum")); err == nil {
			return true
		}
	}
	return false
}

func (d Detector) devicePresent(path string) bool {
	if path == "" {
		return false
	}
	_, err := d.Stat(path)
	return err == nil
}

func (d Detector) usbDevNode(usbPath string) string {
	bus := readTrim(d.ReadFile, filepath.Join(usbPath, "busnum"))
	dev := readTrim(d.ReadFile, filepath.Join(usbPath, "devnum"))
	if bus == "" || dev == "" {
		return ""
	}
	busN, err1 := strconv.Atoi(bus)
	devN, err2 := strconv.Atoi(dev)
	if err1 != nil || err2 != nil {
		return ""
	}
	return filepath.Join(d.DevRoot, "bus", "usb", pad3(busN), pad3(devN))
}

func pad3(n int) string {
	s := strconv.Itoa(n)
	for len(s) < 3 {
		s = "0" + s
	}
	return s
}

func readTrim(readFile func(string) ([]byte, error), path string) string {
	data, err := readFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func (d Detector) softBlocked(iface, netDir string) bool {
	if d.rfkillDirBlocked(filepath.Join(netDir, "phy80211")) {
		return true
	}
	if d.rfkillDirBlocked(filepath.Join(netDir, "device")) {
		return true
	}
	rfDir := filepath.Join(d.SysRoot, "class", "rfkill")
	entries, err := d.ReadDir(rfDir)
	if err != nil {
		return false
	}
	ifaceLower := strings.ToLower(iface)
	for _, ent := range entries {
		base := filepath.Join(rfDir, ent.Name())
		name := strings.ToLower(readTrim(d.ReadFile, filepath.Join(base, "name")))
		kind := strings.ToLower(readTrim(d.ReadFile, filepath.Join(base, "type")))
		soft := readTrim(d.ReadFile, filepath.Join(base, "soft"))
		if soft != "1" {
			continue
		}
		if name == ifaceLower || strings.Contains(name, ifaceLower) {
			return true
		}
		if (kind == "wwan" || kind == "wlan") && MatchesUSBName(iface) && (kind == "wwan" || strings.HasPrefix(ifaceLower, "wlan") || strings.HasPrefix(ifaceLower, "ww")) {
			if strings.HasPrefix(ifaceLower, "ww") && kind == "wwan" {
				return true
			}
		}
	}
	return false
}

func (d Detector) rfkillDirBlocked(root string) bool {
	target, err := d.Readlink(root)
	dir := root
	if err == nil {
		if !filepath.IsAbs(target) {
			dir = filepath.Clean(filepath.Join(filepath.Dir(root), target))
		} else {
			dir = target
		}
	}
	entries, err := d.ReadDir(dir)
	if err != nil {
		return d.softFlag(filepath.Join(dir, "rfkill"))
	}
	for _, ent := range entries {
		name := ent.Name()
		if strings.HasPrefix(name, "rfkill") {
			if d.softFlag(filepath.Join(dir, name)) {
				return true
			}
		}
	}
	return d.softFlag(filepath.Join(dir, "rfkill"))
}

func (d Detector) softFlag(path string) bool {
	if readTrim(d.ReadFile, filepath.Join(path, "soft")) == "1" {
		return true
	}
	return readTrim(d.ReadFile, path) == "1"
}

// Inspect implements Host when Detector is used as the inspect half of a live host.
func (d Detector) InspectLink(iface string) LinkInfo { return d.Inspect(iface) }
