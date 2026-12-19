package relay

import (
	"context"
	"crypto/rand"
	"github.com/bluelightgit/octopus/internal/relay/balancer"
	"github.com/gin-gonic/gin"
	"net/http"
	"sort"
	"sync"
	"time"
)

// Runtime entries contain no headers, credentials or message bodies.
type LiveRequest struct {
	ID, Model, Actual, Channel, Protocol, ClientIP, Session, State string
	Connection, Response, LastFailure                              string
	FirstMS                                                        int64
	Started, Last                                                  int64
	KeyID, ChannelID, Attempts, Events                             int
}
type liveEntry struct {
	LiveRequest
	cancel context.CancelFunc
	admin  bool
}

var runtimeRequests = struct {
	sync.Mutex
	rows map[string]*liveEntry
}{rows: make(map[string]*liveEntry)}

func track(c *gin.Context, m *RelayMetrics, protocol string) func() {
	ctx, cancel := context.WithCancel(c.Request.Context())
	c.Request = c.Request.WithContext(ctx)
	release := m.track(protocol, cancel)
	return func() { release(); cancel() }
}
func (m *RelayMetrics) track(protocol string, cancel context.CancelFunc) func() {
	now := time.Now().UnixMilli()
	row := &liveEntry{LiveRequest: LiveRequest{ID: rand.Text(), Model: m.RequestModel, Protocol: protocol, ClientIP: m.ClientIP, Session: m.SessionTraceID, KeyID: m.APIKeyID, Started: now, Last: now, State: "waiting"}, cancel: cancel}
	m.live = row
	runtimeRequests.Lock()
	runtimeRequests.rows[row.ID] = row
	runtimeRequests.Unlock()
	return func() {
		runtimeRequests.Lock()
		delete(runtimeRequests.rows, row.ID)
		balancer.ChangeLoad(row.ChannelID, row.Actual, -1)
		runtimeRequests.Unlock()
	}
}
func (m *RelayMetrics) routeLive(channel int, name, actual string) {
	if m.live == nil {
		return
	}
	runtimeRequests.Lock()
	defer runtimeRequests.Unlock()
	l := m.live
	balancer.ChangeLoad(l.ChannelID, l.Actual, -1)
	balancer.ChangeLoad(channel, actual, 1)
	l.Channel = name
	l.ChannelID = channel
	l.Actual = actual
	l.Attempts++
	l.State = "waiting"
	l.Last = time.Now().UnixMilli()
}
func (m *RelayMetrics) touchLive() {
	if m.live == nil {
		return
	}
	runtimeRequests.Lock()
	defer runtimeRequests.Unlock()
	if !m.FirstTokenTime.IsZero() {
		m.live.State = "receiving"
	}
	m.live.Last = time.Now().UnixMilli()
	m.live.Events++
}
func RunningRequests() []LiveRequest {
	runtimeRequests.Lock()
	defer runtimeRequests.Unlock()
	active := map[string]bool{}
	for _, v := range runtimeRequests.rows {
		if v.Connection != "" && v.State != "idle" {
			active[v.Connection] = true
		}
	}
	rows := make([]LiveRequest, 0, len(runtimeRequests.rows))
	for _, v := range runtimeRequests.rows {
		if v.State == "idle" && active[v.ID] {
			continue
		}
		rows = append(rows, v.LiveRequest)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Started < rows[j].Started })
	return rows
}
func CancelRequest(id string) bool {
	runtimeRequests.Lock()
	row := runtimeRequests.rows[id]
	if row != nil {
		row.admin = true
	}
	runtimeRequests.Unlock()
	if row == nil || row.cancel == nil {
		return false
	}
	row.cancel()
	return true
}

func (m *RelayMetrics) wasStopped() bool {
	if m.live == nil {
		return false
	}
	runtimeRequests.Lock()
	defer runtimeRequests.Unlock()
	return m.live.admin
}
func (m *RelayMetrics) noteLiveFailure(code int) {
	if m.live == nil {
		return
	}
	runtimeRequests.Lock()
	defer runtimeRequests.Unlock()
	m.live.LastFailure = http.StatusText(code)
	if m.live.LastFailure == "" {
		m.live.LastFailure = "transport"
	}
}
func (t *wsTurns) trackConnection() func() {
	m := t.initial
	now := time.Now().UnixMilli()
	t.connection = rand.Text()
	row := &liveEntry{LiveRequest: LiveRequest{ID: t.connection, Connection: t.connection, Session: m.SessionTraceID, Channel: t.session.channel.Name, ChannelID: t.session.channel.ID, Model: m.RequestModel, Actual: t.session.upstreamModel, KeyID: m.APIKeyID, Protocol: "websocket", State: "idle", ClientIP: m.ClientIP, Started: now, Last: now}, cancel: t.cancel}
	runtimeRequests.Lock()
	runtimeRequests.rows[row.ID] = row
	runtimeRequests.Unlock()
	return func() { runtimeRequests.Lock(); delete(runtimeRequests.rows, row.ID); runtimeRequests.Unlock() }
}
