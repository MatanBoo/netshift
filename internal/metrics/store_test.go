package metrics

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAggregateAndQueryRanges(t *testing.T) {
	st := New("")
	base := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Minute)
	for i := 0; i < 4; i++ {
		st.Record(Sample{Time: base.Add(time.Duration(i) * 10 * time.Second), Interface: "eth0", Success: true, Latency: 20 * time.Millisecond})
		ok := i != 1
		lat := 40 * time.Millisecond
		if !ok {
			lat = 0
		}
		st.Record(Sample{Time: base.Add(time.Duration(i) * 10 * time.Second), Interface: "usb0", Success: ok, Latency: lat})
	}
	st.Record(Sample{Time: base.Add(time.Minute), Interface: "eth0", Success: true, Latency: 22 * time.Millisecond})

	got, err := st.Query("24h", map[string]string{"eth0": "primary", "usb0": "backup"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Interval != "1m" || len(got.Interfaces) != 2 {
		t.Fatalf("24h=%+v", got)
	}
	if got.Interfaces[0].Name != "eth0" {
		t.Fatalf("order=%v", got.Interfaces)
	}
	if len(got.Interfaces[1].Points) == 0 {
		t.Fatal("expected backup points")
	}
	foundLoss := false
	for _, p := range got.Interfaces[1].Points {
		if p.LossPct > 0 {
			foundLoss = true
		}
	}
	if !foundLoss {
		t.Fatalf("expected backup loss in %+v", got.Interfaces[1].Points)
	}

	week, err := st.Query("7d", nil)
	if err != nil {
		t.Fatal(err)
	}
	if week.Interval != "10m" {
		t.Fatalf("7d interval=%s", week.Interval)
	}
	if _, err := st.Query("1h", nil); err == nil {
		t.Fatal("expected invalid range error")
	}
}

func TestPersistAndReload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "metrics.json")
	st := New(path)
	// Keep both samples inside one 1-minute bucket so the assertion does not
	// depend on whether the live clock is near :58/:59.
	base := time.Now().UTC().Truncate(time.Minute).Add(10 * time.Second)
	st.Record(Sample{Time: base, Interface: "eth0", Success: true, Latency: 18 * time.Millisecond})
	st.Record(Sample{Time: base.Add(2 * time.Second), Interface: "eth0", Success: false})
	if err := st.Flush(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("perm=%o", info.Mode().Perm())
	}

	loaded := New(path)
	if err := loaded.Load(); err != nil {
		t.Fatal(err)
	}
	got, err := loaded.Query("24h", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Interfaces) != 1 || len(got.Interfaces[0].Points) == 0 {
		t.Fatalf("reloaded=%+v", got)
	}
	if got.Interfaces[0].Points[0].Samples < 2 {
		t.Fatalf("samples=%+v", got.Interfaces[0].Points[0])
	}
}

func TestBoundsDropOldBuckets(t *testing.T) {
	st := New("")
	old := time.Now().UTC().Add(-8 * 24 * time.Hour)
	st.Record(Sample{Time: old, Interface: "eth0", Success: true, Latency: 10 * time.Millisecond})
	st.Record(Sample{Time: time.Now().UTC(), Interface: "eth0", Success: true, Latency: 12 * time.Millisecond})
	got, err := st.Query("7d", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range got.Interfaces[0].Points {
		if p.Time.Before(time.Now().UTC().Add(-TenMinWindow - time.Hour)) {
			t.Fatalf("old bucket survived: %+v", p)
		}
	}
}
