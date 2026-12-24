package health

import (
	"sort"
	"time"
)

// Sample is one probe round for an interface.
// A round succeeds when a majority of configured targets succeed, so a single
// unreachable target cannot by itself mark the WAN as down.
type Sample struct {
	Time    time.Time
	Success bool
	Latency time.Duration
}

// Stats is a snapshot of rolling-window health metrics.
type Stats struct {
	Samples     int           `json:"samples"`
	Failures    int           `json:"failures"`
	LossPct     float64       `json:"loss_pct"`
	AvgLatency  time.Duration `json:"avg_latency_ns"`
	P95Latency  time.Duration `json:"p95_latency_ns"`
	LastSuccess bool          `json:"last_success"`
	LastLatency time.Duration `json:"last_latency_ns"`
}

// Window keeps samples for a fixed duration and computes loss/latency stats.
type Window struct {
	duration time.Duration
	samples  []Sample
	latBuf   []time.Duration
}

func NewWindow(duration time.Duration) *Window {
	if duration <= 0 {
		duration = 30 * time.Second
	}
	return &Window{duration: duration}
}

// SetDuration changes the rolling window length. Existing samples are kept
// until the next Stats/Add call expires those that fall outside the new span.
func (w *Window) SetDuration(duration time.Duration) {
	if w == nil {
		return
	}
	if duration <= 0 {
		duration = 30 * time.Second
	}
	w.duration = duration
}

func (w *Window) Add(s Sample) {
	w.samples = append(w.samples, s)
	w.expire(s.Time)
}

func (w *Window) expire(now time.Time) {
	cutoff := now.Add(-w.duration)
	i := 0
	for i < len(w.samples) && w.samples[i].Time.Before(cutoff) {
		i++
	}
	if i == 0 {
		return
	}
	n := copy(w.samples, w.samples[i:])
	clear(w.samples[n:])
	w.samples = w.samples[:n]
}

func (w *Window) Stats(now time.Time) Stats {
	w.expire(now)
	st := Stats{Samples: len(w.samples)}
	if st.Samples == 0 {
		return st
	}

	w.latBuf = w.latBuf[:0]
	var sum time.Duration
	for _, s := range w.samples {
		if !s.Success {
			st.Failures++
			continue
		}
		w.latBuf = append(w.latBuf, s.Latency)
		sum += s.Latency
	}
	st.LossPct = float64(st.Failures) / float64(st.Samples) * 100
	if n := len(w.latBuf); n > 0 {
		st.AvgLatency = sum / time.Duration(n)
		st.P95Latency = percentileInPlace(w.latBuf, 95)
	}
	last := w.samples[len(w.samples)-1]
	st.LastSuccess = last.Success
	st.LastLatency = last.Latency
	return st
}

func percentileInPlace(values []time.Duration, p int) time.Duration {
	if len(values) == 0 {
		return 0
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	if p <= 0 {
		return values[0]
	}
	if p >= 100 {
		return values[len(values)-1]
	}
	// Nearest-rank method.
	rank := (p*len(values) + 99) / 100
	if rank < 1 {
		rank = 1
	}
	if rank > len(values) {
		rank = len(values)
	}
	return values[rank-1]
}

// MajoritySuccess reports whether enough targets succeeded that a single
// target outage cannot fail the round. With one target, that target must
// succeed. With two or more, a strict majority must succeed.
func MajoritySuccess(successes, total int) bool {
	if total <= 0 {
		return false
	}
	if total == 1 {
		return successes == 1
	}
	return successes > total/2
}

// MedianLatency returns the median of successful probe latencies.
func MedianLatency(latencies []time.Duration) time.Duration {
	if len(latencies) == 0 {
		return 0
	}
	cp := append([]time.Duration(nil), latencies...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return (cp[mid-1] + cp[mid]) / 2
}
