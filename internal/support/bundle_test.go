package support

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
)

func TestBuildRedactsSecretsAndContainsRequiredFiles(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	body := "interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\nweb:\n  password: hunter2\nnotifications:\n  discord:\n    webhook_url: https://discord.com/api/webhooks/secret\n"
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	payload, err := Build(Input{
		ConfigPath: cfg,
		Status:     api.Status{Active: "eth0", Mode: "auto"},
		DoctorText: "PASS daemon token=abc",
		History:    []map[string]string{{"reason": "failover"}},
		Now:        time.Date(2026, 12, 26, 15, 4, 5, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if DefaultName(time.Date(2026, 12, 26, 15, 4, 5, 0, time.UTC)) != "netshift-support-20261226-150405.tar.gz" {
		t.Fatalf("name=%s", DefaultName(time.Date(2026, 12, 26, 15, 4, 5, 0, time.UTC)))
	}
	files := readTarGz(t, payload)
	for _, name := range []string{"version.txt", "config-redacted.yaml", "status.json", "doctor.txt", "network-state.txt", "history.json", "logs.txt"} {
		if _, ok := files[name]; !ok {
			t.Fatalf("missing %s in %v", name, keys(files))
		}
	}
	joined := files["config-redacted.yaml"] + files["doctor.txt"]
	if strings.Contains(joined, "hunter2") || strings.Contains(joined, "webhooks/secret") || strings.Contains(joined, "token=abc") {
		t.Fatalf("secrets leaked: %s", joined)
	}
}

func TestBuildUsesDaemonLogsWhenJournalUnavailable(t *testing.T) {
	payload, err := Build(Input{
		Status: api.Status{Active: "eth0"},
		Logs:   "2026-12-28T00:00:00Z INFO daemon started password=hunter2\n",
		Now:    time.Date(2026, 12, 28, 1, 2, 3, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	logs := readTarGz(t, payload)["logs.txt"]
	if !strings.Contains(logs, "daemon started") {
		t.Fatalf("logs.txt=%s", logs)
	}
	if strings.Contains(logs, "hunter2") {
		t.Fatalf("daemon logs were not redacted: %s", logs)
	}
}

func TestRunCommandTimesOut(t *testing.T) {
	start := time.Now()
	_, err := runCommand(80*time.Millisecond, "sleep", "2")
	if err == nil {
		t.Fatal("expected hung command to time out")
	}
	if time.Since(start) > time.Second {
		t.Fatalf("timeout took too long: %s", time.Since(start))
	}
}

func readTarGz(t *testing.T, payload []byte) map[string]string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	out := map[string]string{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		out[hdr.Name] = string(data)
	}
	return out
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
