package relay

import (
	"context"
	"github.com/bluelightgit/octopus/internal/model"
	"testing"
)

func TestLiveRequestCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := NewRelayMetrics(1, "model", nil)
	release := m.track("http", cancel)
	m.routeLive(3, "channel", "origin")
	m.touchLive()
	rows := RunningRequests()
	if len(rows) != 1 || rows[0].Events != 1 || rows[0].Actual != "origin" || !CancelRequest(rows[0].ID) || ctx.Err() == nil {
		t.Fatal(rows)
	}
	release()
	if CancelRequest(rows[0].ID) {
		t.Fatal("stale request cancellable")
	}
}

func TestConnectionVisibleBetweenTurns(t *testing.T) {
	m := NewRelayMetrics(1, "test", nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	turns := &wsTurns{initial: m, cancel: cancel, session: &responsesWebsocketSession{channel: &model.Channel{ID: 888, Name: "channel"}}}
	defer turns.trackConnection()()
	if rows := RunningRequests(); len(rows) != 1 || rows[0].State != "idle" {
		t.Fatal(rows)
	}
	turns.add(nil, m)
	if rows := RunningRequests(); len(rows) != 1 || rows[0].Connection == "" || rows[0].State == "idle" {
		t.Fatal(rows)
	}
	turns.pending[0].release()
	if !CancelRequest(turns.connection) || ctx.Err() == nil {
		t.Fatal("idle connection cancel failed")
	}
}
