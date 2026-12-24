package hooks

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"
)

const maxOutputBytes = 2048

// Event is the failover lifecycle event that triggered a hook.
type Event struct {
	Name   string
	From   string
	To     string
	Reason string
	Active string
	Mode   string
}

// Result is the recorded outcome of one hook execution.
type Result struct {
	Event      string        `json:"event"`
	Command    string        `json:"command"`
	ExitCode   int           `json:"exit_code"`
	Duration   time.Duration `json:"duration"`
	DurationMs int64         `json:"duration_ms"`
	Output     string        `json:"output,omitempty"`
	Error      string        `json:"error,omitempty"`
	TimedOut   bool          `json:"timed_out,omitempty"`
	DryRun     bool          `json:"dry_run,omitempty"`
}

// Run executes command asynchronously-safe with a timeout. The caller may
// invoke this from a goroutine; routing must not wait on the result.
func Run(ctx context.Context, command string, ev Event, timeout time.Duration) Result {
	res := Result{Event: ev.Name, Command: command}
	command = strings.TrimSpace(command)
	if command == "" {
		res.Error = "hook command is empty"
		res.ExitCode = -1
		return res
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "sh", "-c", command)
	cmd.Env = append(os.Environ(),
		"NETSHIFT_EVENT="+ev.Name,
		"NETSHIFT_FROM="+ev.From,
		"NETSHIFT_TO="+ev.To,
		"NETSHIFT_REASON="+ev.Reason,
		"NETSHIFT_ACTIVE="+ev.Active,
		"NETSHIFT_MODE="+ev.Mode,
	)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	start := time.Now()
	err := cmd.Run()
	res.Duration = time.Since(start)
	res.DurationMs = res.Duration.Milliseconds()
	res.Output = truncate(buf.String(), maxOutputBytes)
	if runCtx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
		res.ExitCode = -1
		res.Error = fmt.Sprintf("hook timed out after %s", timeout)
		return res
	}
	if err != nil {
		res.Error = err.Error()
		if ee, ok := err.(*exec.ExitError); ok {
			res.ExitCode = ee.ExitCode()
		} else {
			res.ExitCode = -1
		}
		return res
	}
	res.ExitCode = 0
	return res
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}
