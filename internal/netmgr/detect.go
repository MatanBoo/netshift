package netmgr

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// DefaultProbePaths are checked once at startup and on explicit status reads.
var DefaultProbePaths = []string{
	"/run/NetworkManager",
	"/var/run/NetworkManager",
	"/run/NetworkManager/NetworkManager.pid",
	"/var/run/NetworkManager/NetworkManager.pid",
}

// Detector inspects the host for active Linux network managers without spawning
// subprocesses. Tests inject FS roots, ProcRoot, and optional command hooks.
type Detector struct {
	Paths    []string
	ProcRoot string
	SysRoot  string
	RunRoot  string
	EtcRoot  string
	VarRoot  string
	LookPath func(string) (string, error)
	Run      func(name string, args ...string) (string, error)
	stat     func(string) (os.FileInfo, error)
	readFile func(string) ([]byte, error)
	readDir  func(string) ([]os.DirEntry, error)
}

func NewDetector() Detector {
	return Detector{
		Paths:    append([]string(nil), DefaultProbePaths...),
		ProcRoot: "/proc",
		SysRoot:  "/sys",
		RunRoot:  "/run",
		EtcRoot:  "/etc",
		VarRoot:  "/var",
		stat:     os.Stat,
		readFile: os.ReadFile,
		readDir:  os.ReadDir,
	}
}

func (d Detector) withDefaults() Detector {
	if len(d.Paths) == 0 {
		d.Paths = DefaultProbePaths
	}
	if d.ProcRoot == "" {
		d.ProcRoot = "/proc"
	}
	if d.SysRoot == "" {
		d.SysRoot = "/sys"
	}
	if d.RunRoot == "" {
		d.RunRoot = "/run"
	}
	if d.EtcRoot == "" {
		d.EtcRoot = "/etc"
	}
	if d.VarRoot == "" {
		d.VarRoot = "/var"
	}
	if d.stat == nil {
		d.stat = os.Stat
	}
	if d.readFile == nil {
		d.readFile = os.ReadFile
	}
	if d.readDir == nil {
		d.readDir = os.ReadDir
	}
	return d
}

// Detect reports whether NetworkManager appears to be running.
func Detect() bool {
	return NewDetector().Detect()
}

// Detect reports whether NetworkManager appears to be running.
func (d Detector) Detect() bool {
	d = d.withDefaults()
	for _, path := range d.Paths {
		info, err := d.stat(path)
		if err != nil {
			continue
		}
		if info.IsDir() {
			return true
		}
		if pid := readPID(d.readFile, path); pid > 0 && d.pidAlive(pid) {
			return true
		}
		if !info.IsDir() && strings.HasSuffix(path, ".pid") {
			continue
		}
		return true
	}
	return d.procNamed("NetworkManager")
}

func readPID(readFile func(string) ([]byte, error), path string) int {
	data, err := readFile(path)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func (d Detector) pidAlive(pid int) bool {
	_, err := d.stat(filepath.Join(d.ProcRoot, strconv.Itoa(pid)))
	return err == nil
}

func (d Detector) procNamed(name string) bool {
	entries, err := d.readDir(d.ProcRoot)
	if err != nil {
		return false
	}
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		if _, err := strconv.Atoi(ent.Name()); err != nil {
			continue
		}
		comm, err := d.readFile(filepath.Join(d.ProcRoot, ent.Name(), "comm"))
		if err != nil {
			continue
		}
		if strings.TrimSpace(string(comm)) == name {
			return true
		}
	}
	return false
}

// HarmonyActive reports whether route-drift reconciliation should run.
func HarmonyActive(mode string, detected bool) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "enabled":
		return true
	case "disabled":
		return false
	default:
		return detected
	}
}

// ResolvManaged reports whether resolv.conf is owned by NetworkManager or
// systemd-resolved. A missing file is treated as unmanaged.
func ResolvManaged(path string) bool {
	if path == "" {
		path = "/etc/resolv.conf"
	}
	target, err := os.Readlink(path)
	if err == nil {
		lower := strings.ToLower(target)
		return strings.Contains(lower, "networkmanager") ||
			strings.Contains(lower, "systemd/resolve") ||
			strings.Contains(lower, "resolvconf")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	text := strings.ToLower(string(data))
	return strings.Contains(text, "networkmanager") || strings.Contains(text, "systemd-resolved")
}
