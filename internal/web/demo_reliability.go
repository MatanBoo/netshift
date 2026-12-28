package web

import (
	"fmt"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/support"
)

func (d *DemoController) ConfigDocument() (api.ConfigDocument, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	yamlText := d.demoYAMLLocked()
	return api.ConfigDocument{Path: "/etc/netshift/config.yaml", YAML: yamlText}, nil
}

func (d *DemoController) ValidateConfigYAML(yamlText string) error {
	_, err := config.LoadBytes("demo", []byte(yamlText))
	return err
}

func (d *DemoController) ApplyConfig(req api.ConfigApplyRequest) (api.ConfigApplyStatus, error) {
	if err := d.ValidateConfigYAML(req.YAML); err != nil {
		return api.ConfigApplyStatus{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.demoPending {
		return api.ConfigApplyStatus{}, fmt.Errorf("a safe apply is already pending; confirm or rollback first")
	}
	d.demoPrevYAML = d.demoYAMLLocked()
	d.demoYAML = req.YAML
	if !req.Confirm {
		return d.demoApplyStatusLocked(), nil
	}
	timeout := 60 * time.Second
	if req.Timeout != "" {
		if parsed, err := time.ParseDuration(req.Timeout); err == nil {
			timeout = parsed
		}
	}
	d.demoPending = true
	d.demoDeadline = time.Now().Add(timeout)
	d.demoTimeout = int(timeout / time.Second)
	if d.demoTimer != nil {
		d.demoTimer.Stop()
	}
	d.demoTimer = time.AfterFunc(timeout, func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.demoPending {
			d.demoYAML = d.demoPrevYAML
			d.demoPending = false
		}
	})
	return d.demoApplyStatusLocked(), nil
}

func (d *DemoController) ConfirmConfig() (api.ConfigApplyStatus, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.demoPending {
		return api.ConfigApplyStatus{}, fmt.Errorf("no pending safe apply to confirm")
	}
	if d.demoTimer != nil {
		d.demoTimer.Stop()
	}
	d.demoPending = false
	return d.demoApplyStatusLocked(), nil
}

func (d *DemoController) RollbackConfig() (api.ConfigApplyStatus, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.demoPending {
		return api.ConfigApplyStatus{}, fmt.Errorf("no pending safe apply to roll back")
	}
	if d.demoTimer != nil {
		d.demoTimer.Stop()
	}
	d.demoYAML = d.demoPrevYAML
	d.demoPending = false
	return d.demoApplyStatusLocked(), nil
}

func (d *DemoController) ConfigApplyStatus() api.ConfigApplyStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.demoApplyStatusLocked()
}

func (d *DemoController) SupportBundle() (string, []byte, error) {
	st := d.Status()
	now := time.Now()
	payload, err := support.Build(support.Input{
		ConfigPath: "",
		Status:     st,
		DoctorText: "PASS demo",
		History:    d.History(20),
		Now:        now,
	})
	return support.DefaultName(now), payload, err
}

func (d *DemoController) demoApplyStatusLocked() api.ConfigApplyStatus {
	st := api.ConfigApplyStatus{ConfigPath: "/etc/netshift/config.yaml"}
	if !d.demoPending {
		return st
	}
	remain := time.Until(d.demoDeadline).Seconds()
	if remain < 0 {
		remain = 0
	}
	st.Pending = true
	st.RemainingSeconds = remain
	st.TimeoutSeconds = d.demoTimeout
	st.Deadline = d.demoDeadline.UTC().Format(time.RFC3339)
	return st
}

func (d *DemoController) demoYAMLLocked() string {
	if d.demoYAML != "" {
		return d.demoYAML
	}
	return "interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\n"
}
