package daemon

import (
	"fmt"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/support"
)

func (d *Daemon) SupportBundle() (string, []byte, error) {
	st := d.Status()
	rep := d.Doctor()
	var doctorText strings.Builder
	for _, c := range rep.Checks {
		fmt.Fprintf(&doctorText, "%s  %s  %s\n", c.Status, c.Name, c.Detail)
		if c.Hint != "" && c.Status != "PASS" {
			fmt.Fprintf(&doctorText, "      hint: %s\n", c.Hint)
		}
	}
	fmt.Fprintf(&doctorText, "summary: %d passed, %d warned, %d failed\n", rep.Passed, rep.Warned, rep.Failed)

	d.mu.Lock()
	cfgPath := d.cfgPath
	logs := ""
	if d.logs != nil {
		logs = d.logs.Text()
	}
	d.mu.Unlock()
	now := time.Now()
	payload, err := support.Build(support.Input{
		ConfigPath: cfgPath,
		Status:     st,
		DoctorText: doctorText.String(),
		History:    d.History(0),
		Logs:       logs,
		Now:        now,
	})
	if err != nil {
		return "", nil, err
	}
	return support.DefaultName(now), payload, nil
}
