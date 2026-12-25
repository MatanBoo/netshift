package daemon

import (
	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/doctor"
	"github.com/MatanBoo/netshift/internal/rpfilter"
)

// Doctor runs the live read-only diagnostic checks.
func (d *Daemon) Doctor() api.DoctorReport {
	st := d.Status()
	d.mu.Lock()
	cfgPath := d.cfgPath
	sock := d.cfg.API.Socket
	rp := rpfilter.Status{
		Mode:      st.RPFilter.Mode,
		All:       st.RPFilter.All,
		Healthy:   st.RPFilter.Healthy,
		LastError: st.RPFilter.LastError,
	}
	for _, iface := range st.RPFilter.Interfaces {
		rp.Interfaces = append(rp.Interfaces, rpfilter.InterfaceStatus{
			Name:      iface.Name,
			Value:     iface.Value,
			Effective: iface.Effective,
			Adjusted:  iface.Adjusted,
		})
	}
	d.mu.Unlock()
	if cfgPath == "" {
		cfgPath = config.DefaultPath
	}
	if sock == "" {
		sock = config.DefaultSocket
	}
	rep := doctor.Run(doctor.Input{
		ConfigPath:      cfgPath,
		SocketPath:      sock,
		DaemonReachable: true,
		Status:          st,
		RPFilter:        rp,
		Firewall:        doctor.DetectFirewall(doctor.Runner{}),
	})
	return toAPIDoctor(rep)
}

func toAPIDoctor(rep doctor.Report) api.DoctorReport {
	out := api.DoctorReport{
		OK:     rep.OK,
		Passed: rep.Passed,
		Warned: rep.Warned,
		Failed: rep.Failed,
		Checks: make([]api.DoctorCheck, 0, len(rep.Checks)),
	}
	for _, c := range rep.Checks {
		out.Checks = append(out.Checks, api.DoctorCheck{
			ID:     c.ID,
			Name:   c.Name,
			Status: c.Status,
			Detail: c.Detail,
			Hint:   c.Hint,
		})
	}
	return out
}
