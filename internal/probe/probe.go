package probe

import (
	"context"
	"net"
	"sync"
	"time"

	"github.com/MatanBoo/netshift/internal/health"
)

// LinkStatus is the kernel view of a WAN interface.
type LinkStatus struct {
	Name    string
	Exists  bool
	LinkUp  bool
	Address net.IP
	Mask    net.IPMask
	Gateway net.IP
	HasIP   bool
	HasGW   bool
}

// TargetResult is one probe against one target.
type TargetResult struct {
	Target  string
	Success bool
	Latency time.Duration
	Method  string
	Err     error
}

// RoundResult is the aggregated outcome of probing every target once.
type RoundResult struct {
	Success  bool
	Latency  time.Duration
	Results  []TargetResult
	SuccessN int
}

// LinkChecker inspects interface, address, and gateway state.
type LinkChecker interface {
	Inspect(iface, configuredGateway string) (LinkStatus, error)
}

// Prober sends a single bound health check that must not leak onto another WAN.
type Prober interface {
	Probe(ctx context.Context, iface string, src net.IP, target string, timeout time.Duration) TargetResult
}

// AggregateRound converts per-target results into a majority-success round.
func AggregateRound(results []TargetResult) RoundResult {
	out := RoundResult{Results: results}
	var latencies []time.Duration
	for _, r := range results {
		if r.Success {
			out.SuccessN++
			latencies = append(latencies, r.Latency)
		}
	}
	out.Success = health.MajoritySuccess(out.SuccessN, len(results))
	if out.Success {
		out.Latency = health.MedianLatency(latencies)
	}
	return out
}

// ProbeAll runs probes concurrently for every target.
func ProbeAll(ctx context.Context, p Prober, iface string, src net.IP, targets []string, timeout time.Duration) []TargetResult {
	results := make([]TargetResult, len(targets))
	var wg sync.WaitGroup
	wg.Add(len(targets))
	for i, target := range targets {
		go func(i int, target string) {
			defer wg.Done()
			results[i] = p.Probe(ctx, iface, src, target, timeout)
		}(i, target)
	}
	wg.Wait()
	return results
}
