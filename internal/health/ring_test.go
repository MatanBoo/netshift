package health

import (
	"sync"
	"testing"
	"time"
)

func TestRingKeepsNewestSamples(t *testing.T) {
	r := NewRing(3)
	base := time.Unix(1_700_000_000, 0).UTC()
	for i := 0; i < 5; i++ {
		r.Add(Point{Time: base.Add(time.Duration(i) * time.Second), Success: true, Latency: time.Duration(10+i) * time.Millisecond})
	}
	got := r.Snapshot()
	if len(got) != 3 {
		t.Fatalf("len=%d", len(got))
	}
	if got[0].Latency != 12*time.Millisecond || got[2].Latency != 14*time.Millisecond {
		t.Fatalf("unexpected snapshot: %+v", got)
	}
	last, ok := r.Last()
	if !ok || last.Latency != 14*time.Millisecond {
		t.Fatalf("last=%+v ok=%v", last, ok)
	}
}

func TestRingDefaultSizeAndEmpty(t *testing.T) {
	r := NewRing(0)
	if r.Size() != DefaultRingSize {
		t.Fatalf("size=%d", r.Size())
	}
	if _, ok := r.Last(); ok {
		t.Fatal("empty ring should not have last sample")
	}
	if r.Len() != 0 {
		t.Fatalf("len=%d", r.Len())
	}
}

func TestRingSnapshotIsCopy(t *testing.T) {
	r := NewRing(4)
	r.Add(Point{Time: time.Unix(1, 0), Success: false})
	snap := r.Snapshot()
	snap[0].Success = true
	if r.Snapshot()[0].Success {
		t.Fatal("snapshot mutation leaked into ring")
	}
}

func TestJSONPoints(t *testing.T) {
	pts := JSONPoints([]Point{
		{Time: time.Unix(10, 0).UTC(), Success: true, Latency: 25 * time.Millisecond},
		{Time: time.Unix(11, 0).UTC(), Success: false, Latency: 90 * time.Millisecond},
	})
	if pts[0].LatencyMs != 25 {
		t.Fatalf("latency_ms=%v", pts[0].LatencyMs)
	}
	if pts[1].Success || pts[1].LatencyMs != 0 {
		t.Fatalf("failed sample should report 0 latency: %+v", pts[1])
	}
}

func TestRingConcurrentAddSnapshot(t *testing.T) {
	r := NewRing(32)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				r.Add(Point{Time: time.Now(), Success: true, Latency: time.Duration(id+j) * time.Millisecond})
				_ = r.Snapshot()
			}
		}(i)
	}
	wg.Wait()
	if r.Len() != 32 {
		t.Fatalf("len=%d", r.Len())
	}
}
