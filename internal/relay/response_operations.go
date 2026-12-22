package relay

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/bluelightgit/octopus/internal/activity"
	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/helper"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/relay/balancer"
	"github.com/bluelightgit/octopus/internal/server/resp"
	trans "github.com/bluelightgit/octopus/internal/transformer/model"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"
)

var responseIDPattern = regexp.MustCompile("^[a-zA-Z0-9_-]{1,256}$")

func (m *RelayMetrics) bindResponse(groupID int, route affinityRoute, name, id string) {
	if m.ResponseID == id || !responseIDPattern.MatchString(id) || m.APIKeyID <= 0 || db.GetDB() == nil {
		return
	}
	m.ResponseID = id
	// Some compatible upstreams emit response.id without object="response".
	// The validated binding still identifies a turn without adding route keys.
	m.rememberResponseTrace(responsesAffinityKeyForResponseID(groupID, m.RequestModel, id))
	if m.live != nil {
		runtimeRequests.Lock()
		m.live.Response = id
		runtimeRequests.Unlock()
	}
	binding := model.ResponseBinding{Owner: m.APIKeyID, Digest: hashAffinityString(id), GroupID: groupID, GroupName: m.RequestModel, ChannelID: route.ChannelID, ChannelKeyID: route.ChannelKeyID, GrantID: route.ChannelGrantID, UpstreamModel: name, EndpointDigest: hashAffinityString(normalizeAffinityBaseURL(route.BaseURL)), ExpiresAt: time.Now().Add(24 * time.Hour).Unix()}
	if err := db.GetDB().Clauses(clause.OnConflict{DoNothing: true}).Create(&binding).Error; err != nil {
		m.RecordExecutionTrace("response_binding_failed")
	} else {
		m.bound = true
	}
}
func lookupResponse(keyID int, id string) (model.ResponseBinding, bool) {
	var b model.ResponseBinding
	if !responseIDPattern.MatchString(id) {
		return b, false
	}
	res := db.GetDB().Where("owner=? AND digest=? AND expires_at>?", keyID, hashAffinityString(id), time.Now().Unix()).Limit(1).Find(&b)
	return b, res.Error == nil && res.RowsAffected == 1
}

type nativeRoute struct {
	channel      *model.Channel
	key          model.ChannelKey
	base, actual string
	grant        int
}

func resolveNative(ctx context.Context, g model.Group, keyID int, body []byte, b *model.ResponseBinding) (nativeRoute, bool) {
	var pinned *affinityRoute
	if b == nil {
		req := &trans.InternalLLMRequest{RawAPIFormat: trans.APIFormatOpenAIResponse, RawRequest: body}
		if state := buildResponsesStatefulRequestContext(g, keyID, g.Name, req); state != nil {
			pinned = state.PinnedRoute
		}
	} else if g.ID != b.GroupID {
		return nativeRoute{}, false
	}
	it := balancer.NewIterator(g, keyID, g.Name)
	for it.Next() {
		item := it.Item()
		if b != nil && (b.ChannelID != item.ChannelID || b.UpstreamModel != item.ModelName || b.GrantID != item.ChannelGrantID) {
			continue
		}
		ch, k, err := groupItemChannel(ctx, item)
		if err != nil || !ch.Enabled || ch.Type != outbound.OutboundTypeOpenAIResponse {
			continue
		}
		base := ch.GetBaseUrl()
		if b != nil {
			base = ""
			for _, u := range ch.BaseUrls {
				if hashAffinityString(normalizeAffinityBaseURL(u.URL)) == b.EndpointDigest {
					base = u.URL
					break
				}
			}
			if k != 0 && k != b.ChannelKeyID {
				continue
			}
			k = b.ChannelKeyID
		} else if pinned != nil {
			if !pinned.matchesItem(item) || k != 0 && k != pinned.ChannelKeyID {
				continue
			}
			base, _ = findPinnedBaseURL(ch, pinned.BaseURL)
			k = pinned.ChannelKeyID
		}
		key, ok := findPinnedChannelKey(ch, k)
		if !ok || base == "" {
			continue
		}
		return nativeRoute{ch, key, base, item.ModelName, item.ChannelGrantID}, true
	}
	return nativeRoute{}, false
}

// HandleResponseOperation forwards only registered paths. Retrieval never guesses
// a route from a client-supplied model, including after a process restart.
func HandleResponseOperation(c *gin.Context) {
	end := activity.BeginRelayRequest()
	defer end()
	owner := c.GetInt("api_key_id")
	id := c.Param("response_id")
	ctx := c.Request.Context()
	var payload []byte
	var b *model.ResponseBinding
	var name string
	var raw map[string]json.RawMessage
	suffix := strings.TrimPrefix(c.FullPath(), "/v1/responses")
	if id != "" {
		binding, ok := lookupResponse(owner, id)
		if !ok {
			resp.Error(c, 404, "unknown or expired response")
			return
		}
		b = &binding
		name = b.GroupName
		suffix = strings.Replace(suffix, ":response_id", url.PathEscape(id), 1)
	} else {
		var err error
		payload, err = io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, int64(maxSSEEventSize)))
		if err != nil || json.Unmarshal(payload, &raw) != nil || json.Unmarshal(raw["model"], &name) != nil || name == "" {
			resp.Error(c, 400, "model and JSON input required")
			return
		}
		var prev string
		if json.Unmarshal(raw["previous_response_id"], &prev) == nil && prev != "" {
			binding, ok := lookupResponse(owner, prev)
			if !ok || binding.GroupName != name {
				resp.Error(c, 404, "unknown or expired response")
				return
			}
			b = &binding
		}
	}
	if allow := c.GetString("supported_models"); allow != "" && !containsTrimmedString(strings.Split(allow, ","), name) {
		resp.Error(c, 403, "model unavailable")
		return
	}
	g, err := op.GroupGetEnabledMap(name, ctx)
	if err != nil {
		resp.Error(c, 404, "model unavailable")
		return
	}
	rt, ok := resolveNative(ctx, g, owner, payload, b)
	if !ok {
		resp.Error(c, 503, "original Responses route unavailable")
		return
	}
	if id == "" {
		raw["model"], _ = json.Marshal(rt.actual)
		payload, _ = json.Marshal(raw)
	}
	stream := id != "" && c.Query("stream") == "true"
	protocol := "http"
	if stream {
		protocol = "sse"
	}
	m := NewRelayMetrics(owner, name, nil)
	m.ActualModel = rt.actual
	m.ClientIP = c.ClientIP()
	m.Protocol = protocol
	m.ResponseID = id
	defer m.releaseResources()
	// Retrieval, resumption, token counting and cancellation must remain
	// available when new paid work is paused or a cap has been reached.
	if id == "" && !strings.HasSuffix(suffix, "/input_tokens") {
		if err := m.reserveSpend(ctx, rt.channel.ID, rt.actual, payload); err != nil {
			resp.Error(c, http.StatusTooManyRequests, err.Error())
			return
		}
	}
	defer track(c, m, protocol)()
	m.routeLive(rt.channel.ID, rt.channel.Name, rt.actual)
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	if !stream && relayNonStreamTimeout > 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, relayNonStreamTimeout)
		defer stop()
	}
	target := strings.TrimRight(rt.base, "/") + "/responses" + suffix
	if c.Request.URL.RawQuery != "" {
		target += "?" + c.Request.URL.RawQuery
	}
	req, err := http.NewRequestWithContext(ctx, c.Request.Method, target, bytes.NewReader(payload))
	if err != nil {
		resp.Error(c, 502, "invalid upstream URL")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+rt.key.ChannelKey)
	for _, k := range []string{"Accept", "OpenAI-Beta", "X-Client-Request-Id"} {
		if v := c.GetHeader(k); v != "" {
			req.Header.Set(k, v)
		}
	}
	for _, v := range rt.channel.CustomHeader {
		req.Header.Set(v.HeaderKey, v.HeaderValue)
	}
	client, err := helper.ChannelHttpClient(rt.channel)
	if err != nil {
		resp.Error(c, 502, "upstream unavailable")
		return
	}
	start := time.Now()
	res, err := client.Do(req)
	if err != nil {
		resp.Error(c, 502, "request to Responses failed")
		return
	}
	defer res.Body.Close()
	for _, k := range []string{"Content-Type", "X-Request-Id", "Retry-After"} {
		if v := res.Header.Get(k); v != "" {
			c.Header(k, v)
		}
	}
	recorded := false
	recordUsage := func(event []byte, protocol string) {
		if recorded {
			return
		}
		var meta struct{ Response struct{ Status string } }
		if json.Unmarshal(event, &meta) != nil || meta.Response.Status == "queued" || meta.Response.Status == "in_progress" {
			return
		}
		m.Protocol = protocol
		m.readResponsesUsage(event)
		if id != "" && (m.InternalResponse == nil || m.InternalResponse.Usage == nil) &&
			(meta.Response.Status == "cancelled" || meta.Response.Status == "failed" || meta.Response.Status == "completed" || meta.Response.Status == "incomplete") {
			if err := db.GetDB().Model(&model.ResponseBinding{}).Where("owner=? AND digest=? AND reserved_usd>0", owner, hashAffinityString(id)).Update("reserved_usd", 0).Error; err != nil {
				m.RecordExecutionTrace("release_background_reservation_failed")
			}
		}
		if m.InternalResponse != nil {
			recorded = true
			if id != "" {
				m.bound = true
				if !m.reserveUsage() {
					return
				}
			}
			m.RecordExecutionTrace(fmt.Sprintf("responses_operation: %s", c.FullPath()))
			op.ChannelKeyUpdate(rt.key, m.Stats.TotalCost())
			m.Outcome = meta.Response.Status
			ok := m.Outcome == "" || m.Outcome == "completed"
			status := model.AttemptSuccess
			var failure error
			if !ok {
				status = model.AttemptFailed
				failure = fmt.Errorf("response status %s", m.Outcome)
			}
			m.Save(context.WithoutCancel(ctx), ok, failure, []model.ChannelAttempt{{ChannelID: rt.channel.ID, ChannelName: rt.channel.Name, ChannelKeyID: rt.key.ID, ChannelGrantID: rt.grant, ModelName: rt.actual, Status: status, AttemptNum: 1, Duration: int(time.Since(start).Milliseconds())}})
		}
	}
	if strings.Contains(res.Header.Get("Content-Type"), "text/event-stream") {
		c.Header("X-Accel-Buffering", "no")
		c.Header("Cache-Control", "no-cache")
		c.Status(res.StatusCode)
		// Forward the original framing, including id, event and comments.
		scanner := bufio.NewScanner(res.Body)
		scanner.Buffer(make([]byte, 32768), maxSSEEventSize)
		var idle *time.Timer
		if relayStreamIdleTimeout > 0 {
			idle = time.AfterFunc(relayStreamIdleTimeout, cancel)
			defer idle.Stop()
		}
		for scanner.Scan() {
			line := scanner.Bytes()
			if bytes.HasPrefix(line, []byte("data:")) {
				m.RecordUpstreamEvent(time.Now())
				if progress := inspectResponsesEvent(string(line[5:])); progress.Meaningful || progress.Terminal {
					m.SetFirstTokenTime(time.Now())
					if idle != nil {
						idle.Reset(relayStreamIdleTimeout)
					}
				}
			}
			if bytes.HasPrefix(line, []byte("data:")) && bytes.Contains(line, []byte(`"usage"`)) {
				recordUsage(bytes.TrimSpace(line[5:]), "sse")
			}
			if _, err := c.Writer.Write(append(line, '\n')); err != nil {
				return
			}
			if len(line) == 0 {
				c.Writer.Flush()
			}
		}
		if scanner.Err() != nil && c.Request.Context().Err() == nil {
			_, _ = io.WriteString(c.Writer, "event: error\ndata: {\"type\":\"error\",\"code\":\"stream_interrupted\"}\n\n")
			c.Writer.Flush()
		}
		return
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(maxSSEEventSize)+1))
	if err != nil || len(data) > maxSSEEventSize {
		resp.Error(c, 502, "response read failed")
		return
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		if c.Request.Method == http.MethodDelete && b != nil {
			db.GetDB().Delete(b)
		}
		if suffix == "/compact" || (id != "" && c.Request.Method != http.MethodDelete && !strings.HasSuffix(suffix, "/input_items") && !b.Billed) {
			recordUsage(append(append([]byte("{\"response\":"), data...), '}'), "http")

		}
	}
	c.Data(res.StatusCode, res.Header.Get("Content-Type"), data)
}

// A terminal event can race a background GET. Claim before either path
// charges the channel, API key or aggregate counters.
func (m *RelayMetrics) reserveUsage() bool {
	if m.settled || !m.bound || m.InternalResponse == nil || m.InternalResponse.Usage == nil {
		return true
	}
	m.settled = true
	res := db.GetDB().Model(&model.ResponseBinding{}).Where("owner=? AND digest=? AND billed=?", m.APIKeyID, hashAffinityString(m.ResponseID), false).Update("billed", true)
	if res.Error != nil {
		m.RecordExecutionTrace("billing_claim_failed")
		return true
	}
	if res.RowsAffected > 0 {
		return true
	}
	if existing, ok := lookupResponse(m.APIKeyID, m.ResponseID); !ok || !existing.Billed {
		return true
	}
	m.Stats = model.StatsMetrics{}
	m.InternalResponse.Usage = nil
	m.cacheReadCost = 0
	m.cacheWriteCost = 0
	m.RecordExecutionTrace("usage_already_settled")
	return false
}
