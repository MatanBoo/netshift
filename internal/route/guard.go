package route

// DefaultGuard can report and restore a working IPv4 default route.
type DefaultGuard interface {
	HasDefault() bool
	EnsureDefault(specs ...Spec) error
}

// GuardPlan is the last-resort default-route recovery used after a failed
// reconcile, daemon shutdown, or startup following an unclean crash.
func GuardPlan(mgr Manager, specs ...Spec) error {
	if mgr == nil {
		return nil
	}
	if g, ok := mgr.(DefaultGuard); ok {
		if g.HasDefault() {
			return nil
		}
		return g.EnsureDefault(usableSpecs(specs)...)
	}
	return EnsureHostDefault(specs...)
}

func usableSpecs(specs []Spec) []Spec {
	out := make([]Spec, 0, len(specs))
	for _, spec := range specs {
		if spec.Iface == "" {
			continue
		}
		out = append(out, spec)
	}
	return out
}

func (m *Memory) HasDefault() bool {
	if m == nil {
		return false
	}
	if m.Live != nil {
		return len(m.Live) > 0
	}
	return len(m.Specs) > 0 || m.Active.Iface != ""
}

func (m *Memory) EnsureDefault(specs ...Spec) error {
	if m == nil {
		return nil
	}
	if m.HasDefault() {
		return nil
	}
	usable := usableSpecs(specs)
	if len(usable) == 0 {
		return nil
	}
	return m.Reconcile(usable[0])
}
