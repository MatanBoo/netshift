package usage

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fakeReader struct {
	vals map[string][2]uint64
	err  map[string]error
}

func (f *fakeReader) Read(iface string) (uint64, uint64, error) {
	if f.err != nil {
		if err := f.err[iface]; err != nil {
			return 0, 0, err
		}
	}
	v := f.vals[iface]
	return v[0], v[1], nil
}

func TestDeltaAccumulatesAndHandlesReset(t *testing.T) {
	r := &fakeReader{vals: map[string][2]uint64{"usb0": {1000, 200}}}
	tr := NewTracker(r)
	tr.Sample([]string{"usb0"})
	if got := tr.Counts("usb0"); got.Total() != 0 {
		t.Fatalf("first sample should not count boot counters, got %+v", got)
	}

	r.vals["usb0"] = [2]uint64{1500, 260}
	tr.Sample([]string{"usb0"})
	got := tr.Counts("usb0")
	if got.RXBytes != 500 || got.TXBytes != 60 {
		t.Fatalf("delta=%+v", got)
	}

	// USB reconnect: kernel counters restart near zero.
	r.vals["usb0"] = [2]uint64{40, 10}
	tr.Sample([]string{"usb0"})
	got = tr.Counts("usb0")
	if got.RXBytes != 540 || got.TXBytes != 70 {
		t.Fatalf("reset delta=%+v", got)
	}

	r.vals["usb0"] = [2]uint64{90, 15}
	tr.Sample([]string{"usb0"})
	got = tr.Counts("usb0")
	if got.RXBytes != 590 || got.TXBytes != 75 {
		t.Fatalf("post-reset delta=%+v", got)
	}
}

func TestMissingInterfaceKeepsTotals(t *testing.T) {
	r := &fakeReader{
		vals: map[string][2]uint64{"usb0": {100, 20}},
		err:  map[string]error{},
	}
	tr := NewTracker(r)
	tr.Sample([]string{"usb0"})
	r.vals["usb0"] = [2]uint64{180, 50}
	tr.Sample([]string{"usb0"})

	r.err["usb0"] = os.ErrNotExist
	tr.Sample([]string{"usb0"})
	if got := tr.Counts("usb0"); got.RXBytes != 80 || got.TXBytes != 30 {
		t.Fatalf("unplug wiped usage: %+v", got)
	}

	delete(r.err, "usb0")
	r.vals["usb0"] = [2]uint64{12, 4}
	tr.Sample([]string{"usb0"})
	if got := tr.Counts("usb0"); got.RXBytes != 80 || got.TXBytes != 30 {
		t.Fatalf("reconnect first sample should re-baseline, got %+v", got)
	}
	r.vals["usb0"] = [2]uint64{24, 10}
	tr.Sample([]string{"usb0"})
	got := tr.Counts("usb0")
	if got.RXBytes != 92 || got.TXBytes != 36 {
		t.Fatalf("reconnect=%+v", got)
	}
}

func TestLoadDoesNotDoubleCountAfterRestart(t *testing.T) {
	r := &fakeReader{vals: map[string][2]uint64{"eth0": {5000, 1000}}}
	tr := NewTracker(r)
	reset := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tr.Load(Snapshot{
		ResetAt: reset,
		Interfaces: map[string]Counts{
			"eth0": {RXBytes: 111, TXBytes: 22},
		},
	})
	tr.Sample([]string{"eth0"})
	got := tr.Counts("eth0")
	if got.RXBytes != 111 || got.TXBytes != 22 {
		t.Fatalf("restart added kernel counters: %+v", got)
	}
	if !tr.ResetAt().Equal(reset) {
		t.Fatalf("reset_at=%s", tr.ResetAt())
	}
	r.vals["eth0"] = [2]uint64{5100, 1040}
	tr.Sample([]string{"eth0"})
	got = tr.Counts("eth0")
	if got.RXBytes != 211 || got.TXBytes != 62 {
		t.Fatalf("post-restart delta=%+v", got)
	}
}

func TestResetClearsTotals(t *testing.T) {
	r := &fakeReader{vals: map[string][2]uint64{"usb0": {10, 10}}}
	tr := NewTracker(r)
	tr.Sample([]string{"usb0"})
	r.vals["usb0"] = [2]uint64{50, 30}
	tr.Sample([]string{"usb0"})
	tr.Reset()
	if got := tr.Counts("usb0"); got.Total() != 0 {
		t.Fatalf("reset left %+v", got)
	}
	tr.Sample([]string{"usb0"})
	if got := tr.Counts("usb0"); got.Total() != 0 {
		t.Fatalf("first sample after reset counted kernel bytes: %+v", got)
	}
}

func TestSysfsReader(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "class", "net", "usb0", "statistics")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rx_bytes"), []byte("1234\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tx_bytes"), []byte("88\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rx, tx, err := SysfsReader{Root: root}.Read("usb0")
	if err != nil {
		t.Fatal(err)
	}
	if rx != 1234 || tx != 88 {
		t.Fatalf("rx=%d tx=%d", rx, tx)
	}
}

func TestParseLimit(t *testing.T) {
	n, err := ParseLimit(1.5, "GB")
	if err != nil {
		t.Fatal(err)
	}
	if n != uint64(1.5*1024*1024*1024) {
		t.Fatalf("gb=%d", n)
	}
	n, err = ParseLimit(512, "MB")
	if err != nil {
		t.Fatal(err)
	}
	if n != 512*1024*1024 {
		t.Fatalf("mb=%d", n)
	}
	if _, err := ParseLimit(0, "GB"); err == nil {
		t.Fatal("expected error")
	}
}
