package relay

import (
	"context"
	"crypto/rand"
	"github.com/bluelightgit/octopus/internal/relay/balancer"
	"github.com/gin-gonic/gin"
	"sort"
	"sync"
	"time"
)

// Runtime entries contain no headers, credentials or message bodies.
type LiveRequest struct {
	ID, Model, Actual, Channel, Protocol, ClientIP, Session, State string
	Started, Last                                                  int64
	KeyID, ChannelID, Attempts, Events                             int
}
type liveEntry struct {
	LiveRequest
	cancel context.CancelFunc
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
	l.Last = time.Now().UnixMilli()
}
func (m *RelayMetrics) touchLive() {
	if m.live == nil {
		return
	}
	runtimeRequests.Lock()
	defer runtimeRequests.Unlock()
	m.live.State = "receiving"
	m.live.Last = time.Now().UnixMilli()
	m.live.Events++
}
func RunningRequests() []LiveRequest {
	runtimeRequests.Lock()
	defer runtimeRequests.Unlock()
	rows := make([]LiveRequest, 0, len(runtimeRequests.rows))
	for _, v := range runtimeRequests.rows {
		rows = append(rows, v.LiveRequest)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Started < rows[j].Started })
	return rows
}
func CancelRequest(id string) bool {
	runtimeRequests.Lock()
	row := runtimeRequests.rows[id]
	runtimeRequests.Unlock()
	if row == nil || row.cancel == nil {
		return false
	}
	row.cancel()
	return true
}
