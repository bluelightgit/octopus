package relay

import (
	"context"
	"errors"
	dbmodel "github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"testing"
)

func TestOneChargePerAttempt(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	m := NewRelayMetrics(21, "demo", nil)
	m.Stats.InputToken = 10
	m.Save(ctx, true, nil, []dbmodel.ChannelAttempt{{ChannelID: 31, Status: dbmodel.AttemptFailed}, {ChannelID: 32, Status: dbmodel.AttemptSkipped}, {ChannelID: 33, Status: dbmodel.AttemptSuccess}})
	if op.StatsChannelGet(31).RequestFailed != 1 || op.StatsChannelGet(32).RequestFailed != 0 || op.StatsChannelGet(33).RequestSuccess != 1 || op.StatsChannelGet(33).InputToken != 10 || op.StatsAPIKeyGet(21).RequestSuccess != 1 {
		t.Fatal("inconsistent channel statistics")
	}
}
func TestFaultClassification(t *testing.T) {
	for _, code := range []int{400, 401, 403, 404, 422, 429} {
		if isProviderFault(code, errors.New("request rejected")) {
			t.Fatal(code)
		}
	}
	if !isProviderFault(503, errors.New("unavailable")) || isProviderFault(0, context.Canceled) || !stopAtClientError(400) || stopAtClientError(429) {
		t.Fatal("retry policy")
	}
}

func TestAlternateScope(t *testing.T) {
	first := dbmodel.ChannelKey{ID: 1, ChannelKey: "a", Enabled: true}
	second := dbmodel.ChannelKey{ID: 2, ChannelKey: "b", Enabled: true}
	ch := &dbmodel.Channel{Keys: []dbmodel.ChannelKey{first, second}, BaseUrls: []dbmodel.BaseUrl{{URL: "a"}, {URL: "b"}}}
	a := newAlternates(ch, first, "a", 0)
	k, url, ok := a.next(first, "a", 429)
	if !ok || k.ID != 2 || url != "a" {
		t.Fatal("expected key switch")
	}
	k, url, ok = a.next(k, url, 503)
	if !ok || k.ID != 2 || url != "b" {
		t.Fatal("expected URL switch")
	}
	if _, _, ok := newAlternates(ch, first, "a", 1).next(first, "a", 401); ok {
		t.Fatal("switched fixed key")
	}
}
