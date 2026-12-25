package vpn

// LinkInfo is a portable view of one kernel link.
type LinkInfo struct {
	Name   string
	Type   string
	Driver string
	Up     bool
	Index  int
}

// RouteInfo is a portable IPv4 route used for VPN classification.
type RouteInfo struct {
	Table   int
	Dst     string
	Iface   string
	Gateway string
	Prefix  int
	Default bool
}

// RuleInfo is a portable ip rule.
type RuleInfo struct {
	Table    int
	Priority int
	Mark     uint32
}

// Interface is one detected VPN tunnel.
type Interface struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	Driver string `json:"driver,omitempty"`
	Up     bool   `json:"up"`
}

// EndpointRoute is a /32 host route that pins a VPN server via a physical WAN.
type EndpointRoute struct {
	Dest     string `json:"dest"`
	Iface    string `json:"iface"`
	Gateway  string `json:"gateway,omitempty"`
	Metric   int    `json:"metric,omitempty"`
	Migrated bool   `json:"migrated,omitempty"`
}

// Snapshot is the live VPN view used by routing, probes, and status.
type Snapshot struct {
	Interfaces   []Interface     `json:"interfaces"`
	FullTunnel   bool            `json:"full_tunnel"`
	OverlayOnly  bool            `json:"overlay_only"`
	SplitDefault bool            `json:"split_default"`
	Endpoints    []EndpointRoute `json:"endpoints,omitempty"`
}

// AnyTunnel reports whether at least one VPN interface is present.
func (s Snapshot) AnyTunnel() bool {
	return len(s.Interfaces) > 0
}

// Scanner inspects live VPN interfaces and routes.
type Scanner interface {
	Scan() Snapshot
}

// StaticScanner returns a fixed snapshot. Tests use this to inject tunnels.
type StaticScanner struct {
	Snap Snapshot
}

func (s StaticScanner) Scan() Snapshot { return s.Snap }

// EmptyScanner reports no VPN. Non-Linux hosts use this.
type EmptyScanner struct{}

func (EmptyScanner) Scan() Snapshot { return Snapshot{} }
