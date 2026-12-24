package route

import "net"

// Hop is one weighted nexthop in a multipath default route.
type Hop struct {
	Iface   string
	Gateway net.IP
	Weight  int
}

// Plan is the desired default-route layout, including optional ECMP.
type Plan struct {
	Specs     []Spec
	Multipath []Hop
	Metric    int
}

// Planner applies a full route plan, including Linux multipath when present.
type Planner interface {
	ReconcilePlan(plan Plan) error
}

func NormalizeHops(hops []Hop) []Hop {
	out := make([]Hop, 0, len(hops))
	seen := map[string]bool{}
	for _, hop := range hops {
		if hop.Iface == "" || seen[hop.Iface] {
			continue
		}
		seen[hop.Iface] = true
		if hop.Weight < 1 {
			hop.Weight = 1
		}
		if hop.Gateway != nil {
			hop.Gateway = hop.Gateway.To4()
		}
		out = append(out, hop)
	}
	return out
}

func MultipathReady(hops []Hop) bool {
	hops = NormalizeHops(hops)
	if len(hops) < 2 {
		return false
	}
	for _, hop := range hops {
		if hop.Iface == "" {
			return false
		}
	}
	return true
}

func HopsEqual(a, b []Hop) bool {
	a = NormalizeHops(a)
	b = NormalizeHops(b)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Iface != b[i].Iface || a[i].Weight != b[i].Weight || !gwEqualGeneric(a[i].Gateway, b[i].Gateway) {
			return false
		}
	}
	return true
}

func gwEqualGeneric(a, b net.IP) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	aa, bb := a.To4(), b.To4()
	if aa == nil || bb == nil {
		return a.Equal(b)
	}
	return aa.Equal(bb)
}

func poolSet(hops []Hop) map[string]bool {
	out := map[string]bool{}
	for _, hop := range hops {
		out[hop.Iface] = true
	}
	return out
}

// StandbySpecs returns specs that are not part of the multipath pool.
func StandbySpecs(plan Plan) []Spec {
	if !MultipathReady(plan.Multipath) {
		return append([]Spec(nil), plan.Specs...)
	}
	pool := poolSet(plan.Multipath)
	out := make([]Spec, 0, len(plan.Specs))
	for _, spec := range plan.Specs {
		if pool[spec.Iface] {
			continue
		}
		out = append(out, spec)
	}
	return out
}

func (m *Memory) ReconcilePlan(plan Plan) error {
	hops := NormalizeHops(plan.Multipath)
	if MultipathReady(hops) {
		specs := StandbySpecs(plan)
		for _, hop := range hops {
			specs = append(specs, Spec{Iface: hop.Iface, Gateway: hop.Gateway, Metric: plan.Metric})
		}
		if err := m.Reconcile(specs...); err != nil {
			return err
		}
		m.Multipath = hops
		m.MultipathMetric = plan.Metric
		return nil
	}
	m.Multipath = nil
	m.MultipathMetric = 0
	return m.Reconcile(plan.Specs...)
}

func ReconcilePlan(mgr Manager, plan Plan) error {
	if planner, ok := mgr.(Planner); ok {
		return planner.ReconcilePlan(plan)
	}
	if MultipathReady(plan.Multipath) {
		specs := StandbySpecs(plan)
		for _, hop := range plan.Multipath {
			specs = append(specs, Spec{Iface: hop.Iface, Gateway: hop.Gateway, Metric: plan.Metric})
		}
		return mgr.Reconcile(specs...)
	}
	return mgr.Reconcile(plan.Specs...)
}
