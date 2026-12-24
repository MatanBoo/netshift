package health

import (
	"testing"
	"time"
)

func TestWindowLossAndLatency(t *testing.T) {
	w := NewWindow(10 * time.Second)
	base := time.Unix(1_700_000_000, 0)
	w.Add(Sample{Time: base, Success: true, Latency: 20 * time.Millisecond})
	w.Add(Sample{Time: base.Add(2 * time.Second), Success: true, Latency: 40 * time.Millisecond})
	w.Add(Sample{Time: base.Add(4 * time.Second), Success: false})
	w.Add(Sample{Time: base.Add(6 * time.Second), Success: true, Latency: 100 * time.Millisecond})

	st := w.Stats(base.Add(6 * time.Second))
	if st.Samples != 4 {
		t.Fatalf("samples=%d", st.Samples)
	}
	if st.Failures != 1 {
		t.Fatalf("failures=%d", st.Failures)
	}
	if st.LossPct != 25 {
		t.Fatalf("loss=%v", st.LossPct)
	}
	wantAvg := (20 + 40 + 100) * time.Millisecond / 3
	if st.AvgLatency != wantAvg {
		t.Fatalf("avg=%s want %s", st.AvgLatency, wantAvg)
	}
	if st.P95Latency != 100*time.Millisecond {
		t.Fatalf("p95=%s", st.P95Latency)
	}
}

func TestWindowSetDurationKeepsSlowCadenceSamples(t *testing.T) {
	w := NewWindow(30 * time.Second)
	base := time.Unix(1_700_000_000, 0)
	w.Add(Sample{Time: base, Success: true, Latency: 40 * time.Millisecond})
	// A 30s probe cadence would expire the sample from a 30s window just as
	// the next round is due. Expanding the window keeps backup health intact.
	st := w.Stats(base.Add(31 * time.Second))
	if st.Samples != 0 {
		t.Fatalf("expected default window to expire the sample, stats=%+v", st)
	}

	w = NewWindow(30 * time.Second)
	w.SetDuration(180 * time.Second)
	w.Add(Sample{Time: base, Success: true, Latency: 40 * time.Millisecond})
	st = w.Stats(base.Add(31 * time.Second))
	if st.Samples != 1 || !st.LastSuccess || st.LossPct != 0 {
		t.Fatalf("expanded window should keep the slow-cadence sample, stats=%+v", st)
	}
}

func TestWindowExpiresOldSamples(t *testing.T) {
	w := NewWindow(5 * time.Second)
	base := time.Unix(1_700_000_000, 0)
	w.Add(Sample{Time: base, Success: false})
	w.Add(Sample{Time: base.Add(6 * time.Second), Success: true, Latency: 10 * time.Millisecond})
	st := w.Stats(base.Add(6 * time.Second))
	if st.Samples != 1 || st.LossPct != 0 {
		t.Fatalf("expired window stats=%+v", st)
	}
}

func TestMajoritySuccessIgnoresSingleTargetOutage(t *testing.T) {
	if MajoritySuccess(2, 3) != true {
		t.Fatal("2/3 should succeed")
	}
	if MajoritySuccess(1, 3) != false {
		t.Fatal("1/3 should fail")
	}
	if MajoritySuccess(1, 1) != true {
		t.Fatal("1/1 should succeed")
	}
	if MajoritySuccess(1, 2) != false {
		t.Fatal("1/2 is not a majority")
	}
}

func TestMedianLatency(t *testing.T) {
	got := MedianLatency([]time.Duration{30 * time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond})
	if got != 20*time.Millisecond {
		t.Fatalf("median=%s", got)
	}
}
