package support

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/version"
)

const (
	logLines       = 2000
	commandTimeout = 5 * time.Second
)

// Input is everything needed to assemble a redacted support bundle.
type Input struct {
	ConfigPath string
	Status     api.Status
	DoctorText string
	History    any
	Logs       string
	Now        time.Time
}

// DefaultName returns netshift-support-YYYYMMDD-HHMMSS.tar.gz.
func DefaultName(now time.Time) string {
	if now.IsZero() {
		now = time.Now()
	}
	return "netshift-support-" + now.Format("20060102-150405") + ".tar.gz"
}

// Build writes a redacted .tar.gz support archive.
func Build(in Input) ([]byte, error) {
	if in.Now.IsZero() {
		in.Now = time.Now()
	}
	files := map[string][]byte{}
	files["version.txt"] = []byte(version.String() + "\n")

	cfgPath := strings.TrimSpace(in.ConfigPath)
	if cfgPath == "" {
		cfgPath = config.DefaultPath
	}
	if data, err := os.ReadFile(cfgPath); err == nil {
		files["config-redacted.yaml"] = config.RedactYAML(data)
	} else {
		files["config-redacted.yaml"] = []byte(fmt.Sprintf("# unable to read %s: %v\n", cfgPath, err))
	}

	statusJSON, err := json.MarshalIndent(in.Status, "", "  ")
	if err != nil {
		return nil, err
	}
	files["status.json"] = append([]byte(config.RedactText(string(statusJSON))), '\n')

	doctor := strings.TrimSpace(in.DoctorText)
	if doctor == "" {
		doctor = "doctor report unavailable"
	}
	files["doctor.txt"] = []byte(config.RedactText(doctor) + "\n")
	files["network-state.txt"] = []byte(config.RedactText(collectNetworkState()))

	hist, err := json.MarshalIndent(in.History, "", "  ")
	if err != nil {
		hist = []byte("[]")
	}
	files["history.json"] = append([]byte(config.RedactText(string(hist))), '\n')
	files["logs.txt"] = []byte(config.RedactText(collectLogs(in.Logs)))

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	order := []string{"version.txt", "config-redacted.yaml", "status.json", "doctor.txt", "network-state.txt", "history.json", "logs.txt"}
	for _, name := range order {
		body := files[name]
		hdr := &tar.Header{
			Name:    name,
			Mode:    0o644,
			Size:    int64(len(body)),
			ModTime: in.Now,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, err
		}
		if _, err := tw.Write(body); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func collectNetworkState() string {
	var b strings.Builder
	commands := [][]string{
		{"ip", "-d", "link"},
		{"ip", "addr"},
		{"ip", "route", "show", "table", "all"},
		{"ip", "rule"},
	}
	for _, args := range commands {
		fmt.Fprintf(&b, "$ %s\n", strings.Join(args, " "))
		out, err := runCommand(commandTimeout, args[0], args[1:]...)
		if err != nil {
			fmt.Fprintf(&b, "error: %v\n%s\n", err, out)
			continue
		}
		b.Write(out)
		if len(out) == 0 || out[len(out)-1] != '\n' {
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func collectLogs(daemonLogs string) string {
	daemonLogs = strings.TrimSpace(daemonLogs)
	out, err := runCommand(commandTimeout, "journalctl", "-u", "netshift", "--no-pager", "-n", fmt.Sprintf("%d", logLines))
	journal := ""
	if err == nil && len(bytes.TrimSpace(out)) > 0 {
		journal = string(out)
	}
	switch {
	case daemonLogs != "" && journal != "":
		return daemonLogs + "\n\n# journalctl -u netshift\n" + journal
	case daemonLogs != "":
		return daemonLogs + "\n"
	case journal != "":
		return journal
	default:
		return fmt.Sprintf("journalctl unavailable: %v\n%s", err, out)
	}
}

func runCommand(timeout time.Duration, name string, args ...string) ([]byte, error) {
	if timeout <= 0 {
		timeout = commandTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}
