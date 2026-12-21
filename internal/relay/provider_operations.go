package relay

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/bluelightgit/octopus/internal/activity"
	"github.com/bluelightgit/octopus/internal/helper"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/relay/balancer"
	"github.com/bluelightgit/octopus/internal/server/resp"
	trans "github.com/bluelightgit/octopus/internal/transformer/model"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Native operations never fall back to cross-format conversion. The configured
// channel supplies credentials, version prefix and model, never the request URL.
func HandleProviderOperation(c *gin.Context) {
	defer activity.BeginRelayRequest()()
	var raw map[string]json.RawMessage
	if json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, int64(maxSSEEventSize))).Decode(&raw) != nil || raw == nil {
		resp.Error(c, 400, "invalid JSON")
		return
	}
	provider := outbound.OutboundTypeGemini
	name, action, _ := strings.Cut(c.Param("operation"), ":")
	if c.FullPath() == "/v1/messages/count_tokens" {
		provider = outbound.OutboundTypeAnthropic
		action = "count_tokens"
		_ = json.Unmarshal(raw["model"], &name)
	} else if action != "countTokens" && action != "generateContent" && action != "streamGenerateContent" {
		resp.Error(c, 404, "unknown model operation")
		return
	}
	if name == "" {
		resp.Error(c, 400, "model required")
		return
	}
	if allow := c.GetString("supported_models"); allow != "" && !containsTrimmedString(strings.Split(allow, ","), name) {
		resp.Error(c, 403, "model unavailable")
		return
	}
	ctx := c.Request.Context()
	owner := c.GetInt("api_key_id")
	group, err := op.GroupGetEnabledMap(name, ctx)
	if err != nil {
		resp.Error(c, 404, "model unavailable")
		return
	}
	it := balancer.NewIterator(group, owner, name)
	var rt nativeRoute
	for it.Next() {
		item := it.Item()
		ch, k, e := groupItemChannel(ctx, item)
		if e != nil || !ch.Enabled || ch.Type != provider || ch.GetBaseUrl() == "" {
			continue
		}
		key, ok := findPinnedChannelKey(ch, k)
		if !ok {
			continue
		}
		if open, _ := balancer.CircuitStatus(ch.ID, key.ID, it.CircuitModel()); open {
			continue
		}
		rt = nativeRoute{ch, key, ch.GetBaseUrl(), item.ModelName, item.ChannelGrantID}
		break
	}
	if rt.channel == nil {
		resp.Error(c, 503, "no matching native route")
		return
	}
	target := strings.TrimRight(rt.base, "/")
	stream := action == "streamGenerateContent"
	if provider == outbound.OutboundTypeAnthropic {
		raw["model"], _ = json.Marshal(rt.actual)
		target += "/messages/count_tokens"
	} else {
		actual := strings.TrimPrefix(rt.actual, "models/")
		target += "/models/" + url.PathEscape(actual) + ":" + action
		if stream && c.Query("alt") == "sse" {
			target += "?alt=sse"
		}
		delete(raw, "model")
		if inner, exists := raw["generateContentRequest"]; exists {
			var nested map[string]json.RawMessage
			if action != "countTokens" || json.Unmarshal(inner, &nested) != nil || nested == nil {
				resp.Error(c, 400, "invalid token request")
				return
			}
			nested["model"], _ = json.Marshal("models/" + actual)
			raw["generateContentRequest"], _ = json.Marshal(nested)
		}
	}
	payload, _ := json.Marshal(raw)
	m := NewRelayMetrics(owner, name, nil)
	defer m.releaseResources()
	m.ClientIP = c.ClientIP()
	m.ActualModel = rt.actual
	if action == "generateContent" || action == "streamGenerateContent" {
		if err := m.reserveSpend(ctx, rt.channel.ID, rt.actual, payload); err != nil {
			resp.Error(c, http.StatusTooManyRequests, err.Error())
			return
		}
	}
	m.Protocol = "http"
	if stream && c.Query("alt") == "sse" {
		m.Protocol = "sse"
	}
	defer track(c, m, m.Protocol)()
	m.routeLive(rt.channel.ID, rt.channel.Name, rt.actual)
	ctx = c.Request.Context()
	timeout := relayNonStreamTimeout
	if stream {
		timeout = 30 * time.Minute
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(ctx, "POST", target, bytes.NewReader(payload))
	if err != nil {
		resp.Error(c, 502, "invalid endpoint")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if provider == outbound.OutboundTypeAnthropic {
		req.Header.Set("x-api-key", rt.key.ChannelKey)
		req.Header.Set("anthropic-version", "2023-06-01")
		for _, k := range []string{"anthropic-version", "anthropic-beta"} {
			if v := c.GetHeader(k); v != "" {
				req.Header.Set(k, v)
			}
		}
	} else {
		req.Header.Set("x-goog-api-key", rt.key.ChannelKey)
		if rt.channel.ParamOverride != nil && action != "countTokens" {
			if err = applyChannelParameterOverride(req, *rt.channel.ParamOverride, provider); err != nil {
				resp.Error(c, 500, "invalid parameter override")
				return
			}
		}
	}
	for _, h := range rt.channel.CustomHeader {
		req.Header.Set(h.HeaderKey, h.HeaderValue)
	}
	client, err := helper.ChannelHttpClient(rt.channel)
	if err != nil {
		resp.Error(c, 502, "upstream unavailable")
		return
	}
	span := it.StartAttempt(rt.channel.ID, rt.key.ID, rt.channel.Name)
	status := 0
	defer func() {
		outcome := model.AttemptSuccess
		msg := ""
		if err != nil {
			outcome = model.AttemptFailed
			msg = "native operation failed"
		}
		span.End(outcome, status, msg)
		if err == nil {
			balancer.RecordSuccess(rt.channel.ID, rt.key.ID, it.CircuitModel())
		} else if isProviderFault(status, err) {
			balancer.RecordFailure(rt.channel.ID, rt.key.ID, it.CircuitModel())
		}
		rt.key.StatusCode = status
		rt.key.LastUseTimeStamp = time.Now().Unix()
		op.ChannelKeyUpdate(rt.key, m.Stats.TotalCost())
		m.Save(context.WithoutCancel(ctx), err == nil, err, it.Attempts())
	}()
	res, err := client.Do(req)
	if err != nil {
		resp.Error(c, 502, "native operation failed")
		return
	}
	defer res.Body.Close()
	status = res.StatusCode
	c.Header("Content-Type", res.Header.Get("Content-Type"))
	if v := res.Header.Get("Retry-After"); v != "" {
		c.Header("Retry-After", v)
	}
	if status < 200 || status >= 300 {
		rt.key.RetryUntil = retryUntil(status, res.Header.Get("Retry-After"))
		err = errors.New("native upstream rejected request")
		c.Status(status)
		_, _ = io.Copy(c.Writer, res.Body)
		return
	}
	c.Status(status)
	if strings.Contains(res.Header.Get("Content-Type"), "text/event-stream") {
		c.Header("X-Accel-Buffering", "no")
		scan := bufio.NewScanner(res.Body)
		scan.Buffer(make([]byte, 32768), maxSSEEventSize)
		for scan.Scan() {
			line := scan.Bytes()
			if bytes.HasPrefix(line, []byte("data:")) {
				m.RecordUpstreamEvent(time.Now())
				m.SetFirstTokenTime(time.Now())
				m.readGeminiUsage(bytes.TrimSpace(line[5:]))
			}
			if _, err = c.Writer.Write(append(line, '\n')); err != nil {
				return
			}
			if len(line) == 0 {
				c.Writer.Flush()
			}
		}
		err = scan.Err()
		if err == nil && m.UpstreamEventCount == 0 {
			err = errors.New("empty stream")
		}
		return
	}
	data, e := io.ReadAll(io.LimitReader(res.Body, int64(maxSSEEventSize)+1))
	if e != nil || len(data) > maxSSEEventSize {
		err = errors.New("invalid native response")
		resp.Error(c, 502, err.Error())
		return
	}
	if provider == outbound.OutboundTypeGemini && action != "countTokens" {
		if stream {
			var items []json.RawMessage
			if json.Unmarshal(data, &items) == nil {
				for _, item := range items {
					m.readGeminiUsage(item)
				}
			}
		} else {
			m.readGeminiUsage(data)
		}
	}
	_, err = c.Writer.Write(data)
}
func (m *RelayMetrics) readGeminiUsage(data []byte) {
	var obj trans.GeminiGenerateContentResponse
	if json.Unmarshal(data, &obj) != nil || obj.UsageMetadata == nil {
		return
	}
	g := obj.UsageMetadata
	u := &trans.Usage{PromptTokens: int64(g.PromptTokenCount), CompletionTokens: int64(g.CandidatesTokenCount) + int64(g.ThoughtsTokenCount), TotalTokens: int64(g.TotalTokenCount), PromptTokensDetails: &trans.PromptTokensDetails{CachedTokens: int64(g.CachedContentTokenCount)}, CompletionTokensDetails: &trans.CompletionTokensDetails{ReasoningTokens: int64(g.ThoughtsTokenCount)}}
	m.SetInternalResponse(&trans.InternalLLMResponse{Usage: u}, m.ActualModel)
}
