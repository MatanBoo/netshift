package balance

import (
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/virtif"
)

const (
	ModeOff  = "off"
	ModeAuto = "auto"
	ModeOn   = "on"

	DefaultOverflowMbps      = 40.0
	DefaultOverflowLatencyMs = 80.0
	DefaultCooldownSec       = 30
	DefaultSustain           = 6 * time.Second
	hysteresisRatio          = 0.70
	latencyLoadRatio         = 0.35

	ReasonCellularSaver = "cellular_saver"
	ReasonDataCap       = "data_cap"
	ReasonMetered       = "metered"
	ReasonUnhealthy     = "unhealthy"
	ReasonDown          = "down"
	ReasonVirtual       = "virtual"
)

// Policy is the live load-balancing configuration.
type Policy struct {
	Mode              string
	AllowMetered      bool
	OverflowMbps      float64
	OverflowLatencyMs float64
	Cooldown          time.Duration
	Weights           map[string]int
}

// Link is one WAN candidate for eligibility and multipath construction.
type Link struct {
	Name      string
	Gateway   string
	Healthy   bool
	Down      bool
	Cellular  bool
	Saver     bool
	Metered   bool
	DataCap   bool
	Active    bool
	LatencyMs float64
}

// Exclusion explains why a WAN is kept out of the load-balance pool.
type Exclusion struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Hop is one weighted multipath nexthop.
type Hop struct {
	Iface   string `json:"iface"`
	Gateway string `json:"gateway,omitempty"`
	Weight  int    `json:"weight"`
}

// Decision is the evaluated load-balance state for routing and status.
type Decision struct {
	Mode             string
	Splitting        bool
	OverflowActive   bool
	OverflowReason   string
	Eligible         []string
	Excluded         []Exclusion
	Hops             []Hop
	PrimaryMbps      float64
	PrimaryLatencyMs float64
}

// Engine tracks auto-overflow hysteresis across evaluate ticks.
type Engine struct {
	splitting     bool
	overflowSince time.Time
	calmSince     time.Time
	reason        string
}

func ValidMode(mode string) bool {
	switch NormalizeMode(mode) {
	case ModeOff, ModeAuto, ModeOn:
		return true
	default:
		return false
	}
}

func NormalizeMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", ModeOff, "false", "disabled":
		return ModeOff
	case ModeAuto:
		return ModeAuto
	case ModeOn, "true", "enabled":
		return ModeOn
	default:
		return strings.ToLower(strings.TrimSpace(mode))
	}
}

func NormalizePolicy(p Policy) Policy {
	p.Mode = NormalizeMode(p.Mode)
	if !ValidMode(p.Mode) {
		p.Mode = ModeOff
	}
	if p.OverflowMbps <= 0 {
		p.OverflowMbps = DefaultOverflowMbps
	}
	if p.OverflowLatencyMs <= 0 {
		p.OverflowLatencyMs = DefaultOverflowLatencyMs
	}
	if p.Cooldown <= 0 {
		p.Cooldown = time.Duration(DefaultCooldownSec) * time.Second
	}
	if p.Weights == nil {
		p.Weights = map[string]int{}
	}
	cleaned := map[string]int{}
	for name, weight := range p.Weights {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if weight < 1 {
			weight = 1
		}
		cleaned[name] = weight
	}
	p.Weights = cleaned
	return p
}

func WeightFor(weights map[string]int, name string) int {
	if weights != nil {
		if w, ok := weights[name]; ok && w >= 1 {
			return w
		}
	}
	return 1
}

// Classify splits links into eligible pool members and excluded WANs.
// The active healthy WAN always stays eligible so load balancing never
// yanks traffic off the current path. Additional WANs join only when they
// are healthy and, unless allow_metered is set, neither Cellular Saver nor
// metered / data-capped.
func Classify(policy Policy, links []Link) (eligible []Link, excluded []Exclusion) {
	policy = NormalizePolicy(policy)
	for _, link := range links {
		if strings.TrimSpace(link.Name) == "" {
			continue
		}
		if virtif.IsVirtualContainerOrVMInterface(link.Name) {
			excluded = append(excluded, Exclusion{Name: link.Name, Reason: ReasonVirtual})
			continue
		}
		if link.Down || !link.Healthy {
			reason := ReasonUnhealthy
			if link.Down {
				reason = ReasonDown
			}
			excluded = append(excluded, Exclusion{Name: link.Name, Reason: reason})
			continue
		}
		if !link.Active && !policy.AllowMetered {
			if link.Saver {
				excluded = append(excluded, Exclusion{Name: link.Name, Reason: ReasonCellularSaver})
				continue
			}
			if link.DataCap {
				excluded = append(excluded, Exclusion{Name: link.Name, Reason: ReasonDataCap})
				continue
			}
			if link.Metered || link.Cellular {
				excluded = append(excluded, Exclusion{Name: link.Name, Reason: ReasonMetered})
				continue
			}
		}
		eligible = append(eligible, link)
	}
	return eligible, excluded
}

func hopsFrom(policy Policy, eligible []Link) []Hop {
	out := make([]Hop, 0, len(eligible))
	for _, link := range eligible {
		out = append(out, Hop{
			Iface:   link.Name,
			Gateway: link.Gateway,
			Weight:  WeightFor(policy.Weights, link.Name),
		})
	}
	return out
}

func loadTriggered(policy Policy, mbps, latencyMs float64) (bool, string) {
	if mbps >= policy.OverflowMbps {
		return true, "throughput"
	}
	if latencyMs >= policy.OverflowLatencyMs && mbps >= policy.OverflowMbps*latencyLoadRatio {
		return true, "latency_under_load"
	}
	return false, ""
}

func loadCalm(policy Policy, mbps, latencyMs float64) bool {
	return mbps < policy.OverflowMbps*hysteresisRatio && latencyMs < policy.OverflowLatencyMs
}

// Evaluate updates hysteresis and returns the routing decision.
// paused is true in manual override or during a failover self-test.
func (e *Engine) Evaluate(now time.Time, policy Policy, links []Link, primaryMbps, primaryLatencyMs float64, paused bool) Decision {
	policy = NormalizePolicy(policy)
	eligible, excluded := Classify(policy, links)
	dec := Decision{
		Mode:             policy.Mode,
		Eligible:         namesOf(eligible),
		Excluded:         excluded,
		PrimaryMbps:      primaryMbps,
		PrimaryLatencyMs: primaryLatencyMs,
	}

	canSplit := !paused && policy.Mode != ModeOff && len(eligible) >= 2
	if !canSplit {
		e.reset()
		return dec
	}

	switch policy.Mode {
	case ModeOn:
		e.splitting = true
		e.reason = "always"
		e.overflowSince = time.Time{}
		e.calmSince = time.Time{}
	case ModeAuto:
		triggered, reason := loadTriggered(policy, primaryMbps, primaryLatencyMs)
		if triggered {
			e.calmSince = time.Time{}
			if e.overflowSince.IsZero() {
				e.overflowSince = now
			}
			if e.splitting || now.Sub(e.overflowSince) >= DefaultSustain {
				e.splitting = true
				e.reason = reason
			}
		} else if e.splitting {
			e.overflowSince = time.Time{}
			if loadCalm(policy, primaryMbps, primaryLatencyMs) {
				if e.calmSince.IsZero() {
					e.calmSince = now
				}
				if now.Sub(e.calmSince) >= policy.Cooldown {
					e.reset()
				}
			} else {
				e.calmSince = time.Time{}
			}
		} else {
			e.overflowSince = time.Time{}
			e.calmSince = time.Time{}
		}
	}

	if e.splitting && len(eligible) >= 2 {
		dec.Splitting = true
		dec.OverflowActive = policy.Mode == ModeAuto
		dec.OverflowReason = e.reason
		dec.Hops = hopsFrom(policy, eligible)
	} else if len(eligible) < 2 {
		e.reset()
	}
	return dec
}

func (e *Engine) reset() {
	e.splitting = false
	e.overflowSince = time.Time{}
	e.calmSince = time.Time{}
	e.reason = ""
}

func (e *Engine) Splitting() bool { return e.splitting }

func namesOf(links []Link) []string {
	out := make([]string, 0, len(links))
	for _, link := range links {
		out = append(out, link.Name)
	}
	return out
}
