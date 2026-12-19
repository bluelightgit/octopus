package op

import (
	"github.com/bluelightgit/octopus/internal/model"
	"testing"
)

func TestBreakdown(t *testing.T) {
	b := Breakdown{}
	b.add(model.RelayLog{InputTokens: 100, OutputTokens: 10, CachedTokens: 40, Cost: 0.45, Ftut: 210, TotalAttempts: 2})
	b.add(model.RelayLog{Outcome: "failed"})
	if b.Input != 100 || b.Cached != 40 || b.Cost != 0.45 || b.Failures != 1 || b.Retries != 1 || b.Unknown != 1 {
		t.Fatal(b)
	}
}
