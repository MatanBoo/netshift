package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/support"
)

func cmdSupportBundle(args []string) int {
	fs := flag.NewFlagSet("support-bundle", flag.ContinueOnError)
	output := fs.String("o", "", "output .tar.gz path")
	outputLong := fs.String("output", "", "output .tar.gz path")
	socket, cfgPath := clientFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dest := strings.TrimSpace(*output)
	if dest == "" {
		dest = strings.TrimSpace(*outputLong)
	}
	if dest == "" {
		dest = support.DefaultName(time.Now())
	}

	sock := resolveSocket(*socket, *cfgPath)
	if payload, err := downloadSupportBundle(sock); err == nil {
		if err := os.WriteFile(dest, payload, 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		fmt.Println(dest)
		return 0
	}

	var st api.Status
	_ = apiGET(sock, "/v1/status", &st)
	rep := localDoctor(*cfgPath, sock, fmt.Errorf("daemon status collected locally"))
	var doctorText strings.Builder
	for _, c := range rep.Checks {
		fmt.Fprintf(&doctorText, "%s  %s  %s\n", c.Status, c.Name, c.Detail)
	}
	payload, err := support.Build(support.Input{
		ConfigPath: *cfgPath,
		Status:     st,
		DoctorText: doctorText.String(),
		History:    []any{},
		Now:        time.Now(),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if dir := filepath.Dir(dest); dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	if err := os.WriteFile(dest, payload, 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	fmt.Println(dest)
	return 0
}

func downloadSupportBundle(socket string) ([]byte, error) {
	client := api.UnixClient(socket)
	resp, err := client.Get("http://netshift/v1/support-bundle")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("daemon returned HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}
