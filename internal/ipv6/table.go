package ipv6

import (
	"net"
	"sync"

	"github.com/MatanBoo/netshift/internal/route"
)

// MemoryTable is an in-process IPv6 routing table used by unit tests.
type MemoryTable struct {
	mu    sync.Mutex
	Links map[string]*MemoryLink
	Ops   []string
}

// MemoryLink is one simulated interface and its IPv6 default route.
type MemoryLink struct {
	Name       string
	LinkType   string
	Driver     string
	GlobalAddr net.IP
	Gateway    net.IP
	HasDefault bool
	Metric     int
	Protocol   int
	Flags      int
	Table      int
	LinkLocal  bool
}

// Inspect returns the simulated WAN views, skipping protected interfaces.
func (t *MemoryTable) Inspect(names []string) ([]LinkState, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Links == nil {
		t.Links = map[string]*MemoryLink{}
	}
	out := make([]LinkState, 0, len(names))
	for _, name := range names {
		link := t.Links[name]
		if link == nil {
			out = append(out, LinkState{Name: name})
			continue
		}
		if ProtectedInterface(link.Name, link.LinkType, link.Driver) {
			continue
		}
		st := LinkState{
			Name:       link.Name,
			LinkType:   link.LinkType,
			Driver:     link.Driver,
			GlobalAddr: cloneIP(link.GlobalAddr),
			Gateway:    cloneIP(link.Gateway),
			HasDefault: link.HasDefault,
			Metric:     link.Metric,
			Protocol:   link.Protocol,
			Flags:      link.Flags,
			Table:      link.Table,
		}
		if st.HasDefault && st.Gateway != nil {
			route.RememberGateway6(st.Name, st.Gateway)
		}
		out = append(out, st)
	}
	return out, nil
}

// SetDefault installs or updates a simulated ::/0 on iface.
func (t *MemoryTable) SetDefault(iface string, gw net.IP, metric int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ensure()
	if ProtectedInterface(iface, "", "") {
		t.Ops = append(t.Ops, "skip-set:"+iface)
		return nil
	}
	link := t.Links[iface]
	if link == nil {
		link = &MemoryLink{Name: iface}
		t.Links[iface] = link
	}
	if ProtectedInterface(link.Name, link.LinkType, link.Driver) {
		t.Ops = append(t.Ops, "skip-set:"+iface)
		return nil
	}
	link.HasDefault = true
	link.Gateway = cloneIP(gw)
	link.Metric = metric
	t.Ops = append(t.Ops, "set:"+iface)
	if gw != nil {
		route.RememberGateway6(iface, gw)
	}
	return nil
}

// DeleteDefault removes a simulated ::/0 from iface.
func (t *MemoryTable) DeleteDefault(iface string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ensure()
	if ProtectedInterface(iface, "", "") {
		t.Ops = append(t.Ops, "skip-del:"+iface)
		return nil
	}
	link := t.Links[iface]
	if link == nil {
		return nil
	}
	if ProtectedInterface(link.Name, link.LinkType, link.Driver) {
		t.Ops = append(t.Ops, "skip-del:"+iface)
		return nil
	}
	link.HasDefault = false
	t.Ops = append(t.Ops, "del:"+iface)
	return nil
}

// RestoreDefault reinstalls a previously suppressed ::/0.
func (t *MemoryTable) RestoreDefault(saved SavedDefault) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ensure()
	if ProtectedInterface(saved.Iface, "", "") {
		t.Ops = append(t.Ops, "skip-restore:"+saved.Iface)
		return nil
	}
	link := t.Links[saved.Iface]
	if link == nil {
		link = &MemoryLink{Name: saved.Iface}
		t.Links[saved.Iface] = link
	}
	link.HasDefault = true
	if saved.Gateway != nil {
		link.Gateway = cloneIP(saved.Gateway)
	}
	link.Metric = saved.Metric
	link.Protocol = saved.Protocol
	link.Flags = saved.Flags
	link.Table = saved.Table
	t.Ops = append(t.Ops, "restore:"+saved.Iface)
	return nil
}

func (t *MemoryTable) ensure() {
	if t.Links == nil {
		t.Links = map[string]*MemoryLink{}
	}
}

// Link returns a copy of one simulated interface.
func (t *MemoryTable) Link(name string) MemoryLink {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Links == nil || t.Links[name] == nil {
		return MemoryLink{Name: name}
	}
	return *t.Links[name]
}
