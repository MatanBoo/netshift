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
	Apply(active Spec, standby Spec) error
	Reconcile(active Spec, standby Spec) error
}

// Memory is an in-process Manager used by unit tests.
type Memory struct {
	Active  Spec
	Standby Spec
	Calls   int
	Err     error
}

func (m *Memory) Apply(active Spec, standby Spec) error {
	return m.Reconcile(active, standby)
}

func (m *Memory) Reconcile(active Spec, standby Spec) error {
	m.Calls++
	if m.Err != nil {
		return m.Err
	}
	m.Active = active
	m.Standby = standby
	return nil
}
