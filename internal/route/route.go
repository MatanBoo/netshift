package route

import "net"

// Spec is the desired default-route state for one managed interface.
type Spec struct {
	Iface   string
	Gateway net.IP
	Metric  int
}

// Manager applies and reconciles IPv4 default-route metrics.
type Manager interface {
	Apply(specs ...Spec) error
	Reconcile(specs ...Spec) error
}

// Memory is an in-process Manager used by unit tests.
type Memory struct {
	Active          Spec
	Standby         Spec
	Specs           []Spec
	Live            []Observed
	Multipath       []Hop
	MultipathMetric int
	Calls           int
	Err             error
}

// ObserveMultipath returns the simulated ECMP default, if one is installed.
func (m *Memory) ObserveMultipath() (int, []Hop) {
	if m == nil || len(m.Multipath) == 0 {
		return 0, nil
	}
	return m.MultipathMetric, append([]Hop(nil), m.Multipath...)
}

// ObserveMultipathAt returns the simulated ECMP default at metric.
func (m *Memory) ObserveMultipathAt(metric int) []Hop {
	if m == nil || len(m.Multipath) == 0 || m.MultipathMetric != metric {
		return nil
	}
	return append([]Hop(nil), m.Multipath...)
}

// Observe returns simulated live metrics. Tests can set Live to inject drift.
func (m *Memory) Observe() []Observed {
	if m.Live != nil {
		return append([]Observed(nil), m.Live...)
	}
	out := make([]Observed, 0, len(m.Specs)+len(m.Multipath))
	seen := map[string]bool{}
	for _, hop := range m.Multipath {
		out = append(out, Observed{Iface: hop.Iface, Metric: m.MultipathMetric})
		seen[hop.Iface] = true
	}
	for _, spec := range m.Specs {
		if seen[spec.Iface] {
			continue
		}
		out = append(out, Observed{Iface: spec.Iface, Metric: spec.Metric})
	}
	return out
}

func (m *Memory) Apply(specs ...Spec) error {
	return m.Reconcile(specs...)
}

func (m *Memory) Reconcile(specs ...Spec) error {
	m.Calls++
	if m.Err != nil {
		return m.Err
	}
	m.Multipath = nil
	m.MultipathMetric = 0
	m.Specs = append([]Spec(nil), specs...)
	m.Live = make([]Observed, 0, len(specs))
	for _, spec := range specs {
		m.Live = append(m.Live, Observed{Iface: spec.Iface, Metric: spec.Metric})
	}
	if len(specs) == 0 {
		m.Active = Spec{}
		m.Standby = Spec{}
		return nil
	}
	best := 0
	for i := 1; i < len(specs); i++ {
		if specs[i].Metric < specs[best].Metric {
			best = i
		}
	}
	m.Active = specs[best]
	standbySet := false
	for i, spec := range specs {
		if i == best {
			continue
		}
		if !standbySet || spec.Metric < m.Standby.Metric {
			m.Standby = spec
			standbySet = true
		}
	}
	if !standbySet {
		m.Standby = Spec{}
	}
	return nil
}
