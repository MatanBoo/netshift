package route

// Observed is one live default-route metric keyed by interface name.
type Observed struct {
	Iface  string
	Metric int
}

// NeedsReconcile reports whether any desired default-route metric drifted.
// Missing interfaces are ignored so a USB flap does not count as NM drift.
func NeedsReconcile(desired []Spec, observed []Observed) bool {
	if len(desired) == 0 {
		return false
	}
	live := make(map[string]int, len(observed))
	for _, o := range observed {
		if o.Iface == "" {
			continue
		}
		if prev, ok := live[o.Iface]; !ok || o.Metric < prev {
			live[o.Iface] = o.Metric
		}
	}
	for _, spec := range desired {
		if spec.Iface == "" {
			continue
		}
		got, ok := live[spec.Iface]
		if !ok {
			continue
		}
		if got != spec.Metric {
			return true
		}
	}
	return false
}

// Inspector reports live default-route metrics. Optional on Manager.
type Inspector interface {
	Observe() []Observed
}

// Drifted reports whether live metrics differ from specs.
func Drifted(mgr Manager, specs ...Spec) bool {
	insp, ok := mgr.(Inspector)
	if !ok {
		return true
	}
	return NeedsReconcile(specs, insp.Observe())
}
