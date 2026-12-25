package daemon

import (
	"fmt"
	"strings"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/rpfilter"
)

func defaultRPFilterManager() *rpfilter.Manager { return rpfilter.New() }

// SetRPFilterManager overrides live reverse-path filtering. Used by tests.
func (d *Daemon) SetRPFilterManager(mgr *rpfilter.Manager) {
	d.mu.Lock()
	d.rpMgr = mgr
	d.mu.Unlock()
}

func (d *Daemon) rpfilterManagerLocked() *rpfilter.Manager {
	if d.rpMgr == nil {
		d.rpMgr = defaultRPFilterManager()
	}
	d.cfg.NormalizeRPFilter()
	d.rpMgr.SetMode(d.cfg.RPFilter.Mode)
	return d.rpMgr
}

func (d *Daemon) applyRPFilter() {
	d.mu.Lock()
	mgr := d.rpfilterManagerLocked()
	wans := d.wanNamesLocked()
	d.mu.Unlock()
	if mgr == nil {
		return
	}
	st := mgr.Apply(wans)
	if st.LastError != "" && mgr.ShouldLog("rpfilter:"+st.LastError) {
		d.log.Info("rp_filter adjustment skipped", "err", st.LastError)
	}
}

func (d *Daemon) rpfilterStatusLocked() api.RPFilterStatus {
	mgr := d.rpfilterManagerLocked()
	st := mgr.Status(d.wanNamesLocked())
	out := api.RPFilterStatus{
		Mode:       st.Mode,
		All:        st.All,
		Healthy:    st.Healthy,
		LastError:  st.LastError,
		Interfaces: []api.RPFilterInterface{},
	}
	if out.Mode == "" {
		out.Mode = rpfilter.ModeAuto
	}
	for _, iface := range st.Interfaces {
		out.Interfaces = append(out.Interfaces, api.RPFilterInterface{
			Name:      iface.Name,
			Value:     iface.Value,
			Effective: iface.Effective,
			Adjusted:  iface.Adjusted,
		})
	}
	return out
}

// RPFilter returns live reverse-path filtering status.
func (d *Daemon) RPFilter() api.RPFilterStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.rpfilterStatusLocked()
}

// UpdateRPFilter updates rp_filter.mode and immediately reconciles sysctls.
func (d *Daemon) UpdateRPFilter(req api.RPFilterRequest) error {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		return fmt.Errorf("mode is required")
	}
	if mode != rpfilter.ModeAuto && mode != rpfilter.ModeOff {
		return fmt.Errorf("rp_filter.mode must be auto or off")
	}
	d.mu.Lock()
	d.cfg.RPFilter.Mode = mode
	d.cfg.NormalizeRPFilter()
	path := d.cfgPath
	rpCfg := d.cfg.RPFilter
	d.mu.Unlock()
	if path != "" {
		if err := config.UpdateRPFilter(path, rpCfg); err != nil {
			d.log.Warn("could not persist rp_filter.mode to config.yaml; keeping the runtime setting", "path", path, "err", err)
		}
	}
	d.applyRPFilter()
	return d.persistRuntimeState()
}
