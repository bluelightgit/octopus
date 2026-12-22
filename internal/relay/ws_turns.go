package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/bluelightgit/octopus/internal/activity"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/relay/balancer"
	"github.com/gorilla/websocket"
)

// A socket can outlive many generations. Only a pending generation owns a
// capture, activity slot and a bill. Stream IDs separate overlapping requests.
type wsTurn struct {
	m       *RelayMetrics
	lane    string
	release func()
	last    time.Time
}
type wsTurns struct {
	connection   string
	cancel       context.CancelFunc
	firstTimeout time.Duration
	parent       context.Context

	mu      sync.Mutex
	ctx     context.Context
	initial *RelayMetrics
	session *responsesWebsocketSession
	pending []*wsTurn
}

type wsEnvelope struct {
	Type       string
	StreamID   string `json:"stream_id"`
	ResponseID string `json:"response_id"`
	Response   struct{ ID, Status string }
}

func (s *responsesWebsocketSession) createPayload(payload []byte) []byte {
	b := rewriteResponsesWebsocketCreatePayload(payload, s.upstreamModel)
	if s.channel.ParamOverride == nil {
		return b
	}
	var params, body map[string]json.RawMessage
	if json.Unmarshal([]byte(*s.channel.ParamOverride), &params) != nil || json.Unmarshal(b, &body) != nil {
		return b
	}
	for k, v := range params {
		switch k {
		case "model", "stream", "type", "stream_id", "input", "conversation", "previous_response_id", "tools", "tool_choice":
			continue
		}
		body[k] = v
	}
	b, _ = json.Marshal(body)
	return b
}

func (t *wsTurns) add(payload []byte, m *RelayMetrics) {
	var e wsEnvelope
	_ = json.Unmarshal(payload, &e)
	m.Protocol = "websocket"
	m.ActualModel = t.session.upstreamModel
	turn := &wsTurn{m: m, lane: e.StreamID, release: activity.BeginRelayRequest(), last: time.Now()}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.session.channel != nil {
		stop := m.track("websocket", t.cancel)
		runtimeRequests.Lock()
		m.live.Connection = t.connection
		if socket := runtimeRequests.rows[t.connection]; socket != nil {
			socket.Session = m.SessionTraceID
		}
		runtimeRequests.Unlock()
		m.routeLive(t.session.channel.ID, t.session.channel.Name, t.session.upstreamModel)
		release := turn.release
		turn.release = func() {
			stop()
			release()
			runtimeRequests.Lock()
			if socket := runtimeRequests.rows[t.connection]; socket != nil {
				socket.Last = time.Now().UnixMilli()
				socket.Events += m.UpstreamEventCount
				socket.Attempts++
			}
			runtimeRequests.Unlock()
		}
	}
	t.pending = append(t.pending, turn)
}

func (t *wsTurns) observe(kind int, p []byte) {
	var e wsEnvelope
	if kind == websocket.TextMessage {
		_ = json.Unmarshal(p, &e)
	}
	id := e.Response.ID
	if id == "" {
		id = e.ResponseID
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, tr := range t.pending {
		m := tr.m
		if e.StreamID != "" && tr.lane != e.StreamID || id != "" && m.ResponseID != "" && m.ResponseID != id {
			continue
		}
		if id != "" {
			if t.session.channel != nil {
				m.bindResponse(t.session.groupID, t.session.route(), t.session.upstreamModel, id)
			} else {
				m.ResponseID = id
			}
		}
		now := time.Now()
		observeResponsesAffinityFromPayload(t.session.groupID, m.RequestModel, responsesObserver{t.session.responsesStateful, m}, p)
		archiveMediaMessage(m.mediaResponseArchive, kind, p)
		if strings.HasPrefix(e.Type, "response.image_generation_call.") {
			m.skipBodyCapture.Store(true)
		}
		if m.skipBodyCapture.Load() {
			m.observeMediaJSON(p)
		}
		m.RecordUpstreamEventType(e.Type)
		m.RecordUpstreamEvent(now)
		m.RecordClientChunk(now, p)
		progress := inspectResponsesEvent(string(p))
		if progress.Meaningful || progress.Terminal {
			tr.last = now
			m.SetFirstTokenTime(now)
		}
		if !isResponsesWebsocketTerminalEvent(e.Type) && e.Type != "error" {
			return
		}
		m.TerminalSeen = true
		m.readResponsesUsage(p)
		outcome := strings.TrimPrefix(e.Type, "response.")
		if outcome == "error" || (outcome == "completed" && e.Response.Status != "" && e.Response.Status != "completed") {
			outcome = "failed"
		}
		t.pending = append(t.pending[:i], t.pending[i+1:]...)
		t.settle(tr, outcome)
		return
	}
}

func (t *wsTurns) settle(tr *wsTurn, outcome string) {
	defer tr.release()
	s, m := t.session, tr.m
	if m.releaseGeneration != nil {
		defer m.releaseGeneration()
	}
	m.Outcome = outcome
	defer m.releaseResources()
	if s.channel == nil {
		return
	}
	ok := outcome == "completed"
	var cause error
	status := model.AttemptSuccess
	message := ""
	if !ok {
		status = model.AttemptFailed
		message = "websocket response " + outcome
		if outcome == "upstream_disconnected" {
			message = "upstream websocket closed before terminal event"
		}
		cause = errors.New(message)
		m.SetFailureStage(outcome)
	} else {
		m.RecordExecutionTrace("ws_proxy_complete: response.completed")
	}
	attempt := model.ChannelAttempt{ChannelID: s.channel.ID, ChannelKeyID: s.usedKey.ID, ChannelGrantID: s.channelGrantID, ChannelName: s.channel.Name, ModelName: s.upstreamModel, AttemptNum: 1, Duration: int(time.Since(m.StartTime).Milliseconds()), Status: status, Msg: message}
	attempts := []model.ChannelAttempt{attempt}
	if m == t.initial && s.span != nil {
		s.span.End(status, 101, message)
		attempts = s.iter.Attempts()
	}
	m.reserveUsage()
	key := s.usedKey
	key.StatusCode = 101
	key.LastUseTimeStamp = time.Now().Unix()
	op.ChannelKeyUpdate(key, m.Stats.TotalCost())
	if ok {
		balancer.RecordSuccess(s.channel.ID, key.ID, s.iter.CircuitModel())
		if c := s.responsesStateful; c != nil {
			rememberResponsesAffinityRoute(m.APIKeyID, c.LookupKeys, s.route())
		}
	} else if outcome == "upstream_disconnected" || outcome == "timeout" {
		balancer.RecordFailure(s.channel.ID, key.ID, s.iter.CircuitModel())
	} else {
		balancer.ReleaseProbe(s.channel.ID, key.ID, s.iter.CircuitModel())
	}
	m.Save(t.ctx, ok, cause, attempts)
}

func (t *wsTurns) close(result websocketProxyResult) error {
	// Both pumps have exited. Never charge a generation again on socket close.
	if len(t.pending) == 0 {
		return nil
	}
	outcome := "upstream_disconnected"
	var ioErr *responsesWebsocketRelayIOError
	switch {
	case result.lifetimeReached:
		outcome = "lifetime_exceeded"
	case errors.Is(result.err, context.DeadlineExceeded):
		outcome = "timeout"
	case errors.Is(result.err, context.Canceled):
		outcome = "cancelled"
	case isExpectedWebsocketIdleTimeout(result.err):
		outcome = "timeout"
	case errors.As(result.err, &ioErr) && ((result.source == "client_to_upstream" && ioErr.Op == "read") || (result.source == "upstream_to_client" && ioErr.Op == "write")):
		outcome = "client_disconnected"
	}
	for _, tr := range t.pending {
		tr.m.RecordExecutionTrace(fmt.Sprintf("ws_incomplete: source=%s outcome=%s", result.source, outcome))
		t.settle(tr, outcome)
	}
	t.pending = nil
	return result.err
}

func (t *wsTurns) expired(now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, tr := range t.pending {
		if t.firstTimeout > 0 && tr.m.FirstTokenTime.IsZero() && now.Sub(tr.m.StartTime) >= t.firstTimeout {
			return true
		}
		if relayStreamIdleTimeout > 0 && now.Sub(tr.last) >= relayStreamIdleTimeout {
			return true
		}
	}
	return false
}
func (t *wsTurns) watch(ctx context.Context, cancel context.CancelCauseFunc, done chan struct{}) {
	defer close(done)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if t.expired(now) {
				cancel(context.DeadlineExceeded)
				return
			}
		}
	}
}
