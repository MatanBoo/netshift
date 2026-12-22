package history

import (
	"path/filepath"
	"testing"
	"time"
)

func TestRingBufferAndJSONL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	log := New(2, path)
	for i := 0; i < 3; i++ {
		if err := log.Append(Event{Time: time.Unix(int64(i), 0).UTC(), From: "eth0", To: "usb0", Reason: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	recent := log.Recent(10)
	if len(recent) != 2 {
		t.Fatalf("ring size=%d", len(recent))
	}
	if recent[0].Time.Unix() != 1 || recent[1].Time.Unix() != 2 {
		t.Fatalf("unexpected events: %+v", recent)
	}

	loaded := New(10, path)
	if err := loaded.Load(); err != nil {
		t.Fatal(err)
	}
	if len(loaded.Recent(10)) != 3 {
		t.Fatalf("jsonl should retain all persisted events, got %d", len(loaded.Recent(10)))
	}
}
