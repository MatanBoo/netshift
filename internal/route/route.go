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
	Active  Spec
	Standby Spec
	Specs   []Spec
	Calls   int
	Err     error
}

func (m *Memory) Apply(specs ...Spec) error {
	return m.Reconcile(specs...)
}

func (m *Memory) Reconcile(specs ...Spec) error {
	m.Calls++
	if m.Err != nil {
		return m.Err
	}
	m.Specs = append([]Spec(nil), specs...)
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
