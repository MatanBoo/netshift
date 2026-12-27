package daemon

import (
	"fmt"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/balance"
	"github.com/MatanBoo/netshift/internal/failover"
	"github.com/MatanBoo/netshift/internal/route"
	"github.com/MatanBoo/netshift/internal/usage"
	"github.com/MatanBoo/netshift/internal/virtif"
)

type lbRuntime struct {
	engine     balance.Engine
	decision   balance.Decision
	lastSample map[string]byteSample
	mbps       map[string]float64
}

type byteSample struct {
	rx, tx uint64
	at     time.Time
}

func (d *Daemon) loadBalancePolicyLocked() balance.Policy {
	cfg := d.cfg.LoadBalance
	return balance.NormalizePolicy(balance.Policy{
		Mode:              cfg.Mode,
		AllowMetered:      cfg.AllowMetered,
		OverflowMbps:      cfg.OverflowMbps,
		OverflowLatencyMs: cfg.OverflowLatencyMs,
		Cooldown:          time.Duration(cfg.CooldownSec) * time.Second,
		Weights:           cfg.Weights,
	})
}

func (d *Daemon) sampleLoadLocked(now time.Time) {
	if d.lb.lastSample == nil {
		d.lb.lastSample = map[string]byteSample{}
	}
	if d.lb.mbps == nil {
		d.lb.mbps = map[string]float64{}
	}
	reader := d.usageReader
	if reader == nil {
		reader = usage.SysfsReader{}
	}
	for _, iface := range d.ifaces {
		name := iface.cfg.Name
		rx, tx, err := reader.Read(name)
		if err != nil {
			continue
		}
		prev, ok := d.lb.lastSample[name]
		d.lb.lastSample[name] = byteSample{rx: rx, tx: tx, at: now}
		if !ok || prev.at.IsZero() {
			continue
		}
		elapsed := now.Sub(prev.at).Seconds()
		if elapsed <= 0 {
			continue
		}
		delta := float64(0)
		if rx >= prev.rx {
			delta += float64(rx - prev.rx)
		}
		if tx >= prev.tx {
			delta += float64(tx - prev.tx)
		}
		d.lb.mbps[name] = (delta * 8) / elapsed / 1_000_000
	}
}

func (d *Daemon) balanceLinksLocked(now time.Time, snaps []failover.Snapshot) []balance.Link {
	active := d.engine.Active()
	byName := map[string]failover.Snapshot{}
	for _, snap := range snaps {
		byName[snap.Name] = snap
	}
	capIfaces := map[string]bool{}
	if d.dataCap.enabled {
		for _, name := range d.capInterfacesLocked() {
			capIfaces[name] = true
		}
	}
	out := make([]balance.Link, 0, len(d.ifaces))
	for i, iface := range d.ifaces {
		snap := byName[iface.cfg.Name]
		if snap.Name == "" && i < len(snaps) {
			snap = snaps[i]
		}
		state := snap.Classify(d.cfg.Failover.MinSamples, d.cfg.Failover.PacketLossThreshold, d.cfg.Failover.LatencyThreshold.Duration())
		role := string(failover.RoleForPriority(i+1, len(d.ifaces)))
		cellular := d.isCellularLocked(iface.cfg.Name, role)
		latency := float64(snap.AvgLatency) / float64(time.Millisecond)
		if iface.ring != nil {
			if last, ok := iface.ring.Last(); ok && last.Success {
				latency = float64(last.Latency) / float64(time.Millisecond)
			}
		}
		out = append(out, balance.Link{
			Name:      iface.cfg.Name,
			Gateway:   snap.Gateway,
			Healthy:   state == failover.StateUp && !snap.Unreachable(d.cfg.Failover.MinSamples),
			Down:      snap.Unreachable(d.cfg.Failover.MinSamples) || state == failover.StateDown,
			Cellular:  cellular,
			Saver:     d.ecoStandby && d.saverAppliesToLocked(iface.cfg.Name),
			Metered:   cellular || capIfaces[iface.cfg.Name],
			DataCap:   capIfaces[iface.cfg.Name],
			Active:    iface.cfg.Name == active,
			LatencyMs: latency,
		})
	}
	return out
}

func (d *Daemon) evaluateLoadBalanceLocked(now time.Time, snaps []failover.Snapshot) balance.Decision {
	d.sampleLoadLocked(now)
	policy := d.loadBalancePolicyLocked()
	links := d.balanceLinksLocked(now, snaps)
	active := d.engine.Active()
	mbps := d.lb.mbps[active]
	latency := 0.0
	for _, link := range links {
		if link.Name == active {
			latency = link.LatencyMs
			break
		}
	}
	paused := d.engine.Mode() == failover.ModeManual || d.test.running || d.vpnPauseECMPLocked()
	dec := d.lb.engine.Evaluate(now, policy, links, mbps, latency, paused)
	if d.vpnPauseECMPLocked() {
		dec.Splitting = false
		dec.Hops = nil
		dec.OverflowActive = false
		dec.OverflowReason = "vpn_protect"
	}
	d.lb.decision = dec
	return dec
}

func (d *Daemon) buildRoutePlanLocked(active string, snaps []failover.Snapshot) route.Plan {
	specs := routeSpecs(active, snaps, d.cfg.ChainNames(), d.cfg.Routing.ActiveMetric, d.cfg.Routing.StandbyMetric)
	plan := route.Plan{Specs: specs, Metric: d.cfg.Routing.ActiveMetric}
	dec := d.lb.decision
	if !dec.Splitting || len(dec.Hops) < 2 {
		return plan
	}
	byName := map[string]failover.Snapshot{}
	for _, snap := range snaps {
		byName[snap.Name] = snap
	}
	hops := make([]route.Hop, 0, len(dec.Hops))
	pool := map[string]bool{}
	for _, hop := range dec.Hops {
		if virtif.IsVirtualContainerOrVMInterface(hop.Iface) {
			continue
		}
		gw := parseIP(hop.Gateway)
		if gw == nil {
			if snap, ok := byName[hop.Iface]; ok {
				gw = parseIP(snap.Gateway)
			}
		}
		if gw == nil {
			gw = route.CachedGateway(hop.Iface)
		}
		hops = append(hops, route.Hop{Iface: hop.Iface, Gateway: gw, Weight: hop.Weight})
		pool[hop.Iface] = true
	}
	plan.Multipath = hops
	for i := range plan.Specs {
		if pool[plan.Specs[i].Iface] {
			plan.Specs[i].Metric = d.cfg.Routing.ActiveMetric
		}
	}
	return plan
}

func (d *Daemon) applyRoutePlan(plan route.Plan) error {
	d.routeMu.Lock()
	defer d.routeMu.Unlock()
	err := route.ReconcilePlan(d.routes, plan)
	if err != nil {
		if guardErr := route.GuardPlan(d.routes, plan.Specs...); guardErr != nil {
			d.log.Warn("route reconcile failed and default-route fail-safe could not recover", "err", err, "guard", guardErr)
		} else {
			d.log.Warn("route reconcile failed; default-route fail-safe kept a working default", "err", err)
		}
	}
	return err
}

func (d *Daemon) loadBalanceStatusLocked() api.LoadBalanceStatus {
	policy := d.loadBalancePolicyLocked()
	dec := d.lb.decision
	weights := map[string]int{}
	for name, weight := range policy.Weights {
		weights[name] = weight
	}
	st := api.LoadBalanceStatus{
		Mode:              policy.Mode,
		AllowMetered:      policy.AllowMetered,
		OverflowMbps:      policy.OverflowMbps,
		OverflowLatencyMs: policy.OverflowLatencyMs,
		CooldownSec:       int(policy.Cooldown / time.Second),
		Weights:           weights,
		Splitting:         dec.Splitting,
		OverflowActive:    dec.OverflowActive,
		OverflowReason:    dec.OverflowReason,
		Eligible:          []api.LoadBalanceLink{},
		Excluded:          []api.LoadBalanceExclusion{},
		Hops:              []api.LoadBalanceHop{},
		PrimaryMbps:       dec.PrimaryMbps,
		PrimaryLatencyMs:  dec.PrimaryLatencyMs,
	}
	for _, name := range dec.Eligible {
		st.Eligible = append(st.Eligible, api.LoadBalanceLink{Name: name, Weight: balance.WeightFor(policy.Weights, name)})
	}
	for _, ex := range dec.Excluded {
		st.Excluded = append(st.Excluded, api.LoadBalanceExclusion{Name: ex.Name, Reason: ex.Reason})
	}
	for _, hop := range dec.Hops {
		st.Hops = append(st.Hops, api.LoadBalanceHop{Iface: hop.Iface, Gateway: hop.Gateway, Weight: hop.Weight})
	}
	return st
}

func (d *Daemon) inBalancePoolLocked(name string) bool {
	if !d.lb.decision.Splitting {
		return false
	}
	for _, hop := range d.lb.decision.Hops {
		if hop.Iface == name {
			return true
		}
	}
	return false
}

// UpdateLoadBalance applies live load-balancing settings and persists them.
func (d *Daemon) UpdateLoadBalance(req api.LoadBalanceRequest) error {
	if !req.HasUpdate() {
		return fmt.Errorf("mode, allow_metered, overflow_mbps, overflow_latency_ms, cooldown_sec, or weights is required")
	}
	d.mu.Lock()
	next := d.cfg.LoadBalance
	if req.Mode != nil {
		mode := balance.NormalizeMode(*req.Mode)
		if !balance.ValidMode(mode) {
			d.mu.Unlock()
			return fmt.Errorf("mode must be off, auto, or on")
		}
		next.Mode = mode
	}
	if req.AllowMetered != nil {
		next.AllowMetered = *req.AllowMetered
	}
	if req.OverflowMbps != nil {
		if *req.OverflowMbps <= 0 {
			d.mu.Unlock()
			return fmt.Errorf("overflow_mbps must be > 0")
		}
		next.OverflowMbps = *req.OverflowMbps
	}
	if req.OverflowLatencyMs != nil {
		if *req.OverflowLatencyMs <= 0 {
			d.mu.Unlock()
			return fmt.Errorf("overflow_latency_ms must be > 0")
		}
		next.OverflowLatencyMs = *req.OverflowLatencyMs
	}
	if req.CooldownSec != nil {
		if *req.CooldownSec < 1 || *req.CooldownSec > 3600 {
			d.mu.Unlock()
			return fmt.Errorf("cooldown_sec must be between 1 and 3600")
		}
		next.CooldownSec = *req.CooldownSec
	}
	if req.Weights != nil {
		cleaned := map[string]int{}
		for name, weight := range *req.Weights {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			if weight < 1 {
				d.mu.Unlock()
				return fmt.Errorf("weights must be integers >= 1")
			}
			cleaned[name] = weight
		}
		next.Weights = cleaned
	}
	d.cfg.LoadBalance = next
	d.cfg.NormalizeLoadBalance()
	now := d.clock()
	snaps := d.snapshotsLocked(now)
	d.evaluateLoadBalanceLocked(now, snaps)
	active := d.engine.Active()
	plan := d.buildRoutePlanLocked(active, snaps)
	d.mu.Unlock()
	if err := d.applyRoutePlan(plan); err != nil {
		d.log.Warn("route reconcile failed after load-balance update", "err", err)
	}
	d.wakeAllProbes()
	return d.persistRuntimeState()
}
