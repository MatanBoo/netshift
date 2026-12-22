package probe

import (
	"testing"
	"time"
)

func TestAggregateRoundMajority(t *testing.T) {
	round := AggregateRound([]TargetResult{
		{Target: "1.1.1.1", Success: true, Latency: 20 * time.Millisecond},
		{Target: "8.8.8.8", Success: false},
		{Target: "9.9.9.9", Success: true, Latency: 40 * time.Millisecond},
	})
	if !round.Success {
		t.Fatal("majority of targets succeeded; round should succeed")
	}
	if round.Latency != 30*time.Millisecond {
		t.Fatalf("median latency=%s", round.Latency)
	}

	fail := AggregateRound([]TargetResult{
		{Target: "1.1.1.1", Success: true, Latency: 20 * time.Millisecond},
		{Target: "8.8.8.8", Success: false},
		{Target: "9.9.9.9", Success: false},
	})
	if fail.Success {
		t.Fatal("minority success should fail the round")
	}
}
