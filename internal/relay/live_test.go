package relay

import (
	"context"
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
