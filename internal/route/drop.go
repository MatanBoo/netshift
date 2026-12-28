package route

// DefaultDropper removes leftover IPv4 default routes owned by interfaces
// that netshift no longer manages.
type DefaultDropper interface {
	DropDefaults(ifaces ...string) error
}

// DropRemoved asks mgr to delete default routes for ifaces when it can.
func DropRemoved(mgr Manager, ifaces ...string) error {
	if mgr == nil || len(ifaces) == 0 {
		return nil
	}
	dropper, ok := mgr.(DefaultDropper)
	if !ok {
		return nil
	}
	return dropper.DropDefaults(ifaces...)
}

func uniqueDropNames(ifaces []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(ifaces))
	for _, name := range ifaces {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// DropDefaults removes simulated default routes for the named interfaces.
func (m *Memory) DropDefaults(ifaces ...string) error {
	if m == nil {
		return nil
	}
	drop := map[string]bool{}
	for _, name := range uniqueDropNames(ifaces) {
		drop[name] = true
	}
	if len(drop) == 0 {
		return nil
	}
	kept := make([]Spec, 0, len(m.Specs))
	for _, spec := range m.Specs {
		if drop[spec.Iface] {
			continue
		}
		kept = append(kept, spec)
	}
	m.Specs = kept
	if m.Live != nil {
		live := make([]Observed, 0, len(m.Live))
		for _, obs := range m.Live {
			if drop[obs.Iface] {
				continue
			}
			live = append(live, obs)
		}
		m.Live = live
	}
	if drop[m.Active.Iface] {
		m.Active = Spec{}
	}
	if drop[m.Standby.Iface] {
		m.Standby = Spec{}
	}
	if len(m.Multipath) > 0 {
		hops := make([]Hop, 0, len(m.Multipath))
		for _, hop := range m.Multipath {
			if drop[hop.Iface] {
				continue
			}
			hops = append(hops, hop)
		}
		m.Multipath = hops
	}
	return nil
}
