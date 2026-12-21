package relay

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/bluelightgit/octopus/internal/helper"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/relay/balancer"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
)

type RouteHealth struct {
	Group, Channel, Model, Host, State, Protocol string
	Member, KeyID, ChannelID, Endpoint, Delay    int
	Cooldown                                     int64
	Capabilities                                 []string
}

func routeInfo(ctx context.Context, group model.Group, item model.GroupItem) []RouteHealth {
	ch, fixed, err := groupItemChannel(ctx, item)
	row := RouteHealth{Member: item.ID, ChannelID: item.ChannelID, Group: group.Name, Model: item.ModelName, State: "unavailable", Capabilities: []string{}}
	if err != nil {
		return []RouteHealth{row}
	}
	row.Channel = ch.Name
	row.Protocol = string(outboundProtocolFamily(ch.Type))
	if row.Protocol == "" {
		row.Protocol = map[outbound.OutboundType]string{outbound.OutboundTypeOpenAIEmbedding: "embedding", outbound.OutboundTypeOpenAIImageGeneration: "image", outbound.OutboundTypeOpenAIImageEdit: "image_edit", outbound.OutboundTypeOpenAITranscription: "transcription", outbound.OutboundTypeOpenAIRealtime: "realtime", outbound.OutboundTypeVolcengine: "volcengine"}[ch.Type]
	}
	row.Capabilities = []string{"HEAD"}
	switch ch.Type {
	case outbound.OutboundTypeOpenAIResponse:
		row.Capabilities = append(row.Capabilities, "HTTP", "SSE", "compact", "background", "tools", "custom tools", "input_tokens", "previous_response_id")
		if group.GetResponsesWebsocketEnabled() {
			row.Capabilities = append(row.Capabilities, "WS")
		}
	case outbound.OutboundTypeOpenAIChat, outbound.OutboundTypeAnthropic:
		row.Capabilities = append(row.Capabilities, "HTTP", "SSE", "tools")
		if ch.Type == outbound.OutboundTypeAnthropic {
			row.Capabilities = append(row.Capabilities, "count_tokens")
		}
	case outbound.OutboundTypeGemini:
		row.Capabilities = append(row.Capabilities, "HTTP", "SSE", "generateContent", "countTokens")
	case outbound.OutboundTypeOpenAIRealtime:
		row.Capabilities = append(row.Capabilities, "Realtime")
	}
	rows := []RouteHealth{}
	circuit := item.ModelName
	if item.ChannelGrantID != 0 {
		circuit = fmt.Sprintf("\x00grant:%d", item.ChannelGrantID)
	}
	for _, k := range ch.Keys {
		if fixed > 0 && fixed != k.ID {
			continue
		}
		for i, endpoint := range ch.BaseUrls {
			h := row
			h.KeyID = k.ID
			h.Endpoint = i
			h.Delay = endpoint.Delay
			u, err := url.Parse(endpoint.URL)
			if err == nil {
				h.Host = u.Host
			}
			open, remaining := balancer.CircuitStatus(ch.ID, k.ID, circuit)
			switch {
			case !k.Enabled || !ch.Enabled || k.ChannelKey == "" || h.Host == "":
				h.State = "disabled"
			case k.CoolingDown(time.Now().Unix()):
				h.State = "cooling"
				h.Cooldown = k.RetryUntil - time.Now().Unix()
				if k.RetryUntil == 0 {
					h.Cooldown = k.LastUseTimeStamp + 300 - time.Now().Unix()
				}
			case open:
				h.State = "circuit"
				h.Cooldown = int64(remaining.Seconds())
			default:
				h.State = "ready"
			}
			rows = append(rows, h)
		}
	}
	if len(rows) == 0 {
		return []RouteHealth{row}
	}
	return rows
}
func Health(ctx context.Context) ([]RouteHealth, error) {
	gs, err := op.GroupList(ctx)
	if err != nil {
		return nil, err
	}
	rows := []RouteHealth{}
	for _, g := range gs {
		if len(g.Items) == 0 {
			rows = append(rows, RouteHealth{Group: g.Name, State: "unavailable", Capabilities: []string{}})
		}
		for _, item := range g.Items {
			rows = append(rows, routeInfo(ctx, g, item)...)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Group < rows[j].Group })
	return rows, nil
}

type Probe struct {
	Group, Mode             string
	Member, KeyID, Endpoint int
}
type ProbeResult struct {
	Status           int
	FirstMS, TotalMS int64
	OK               bool
}

func RunProbe(ctx context.Context, p Probe) (result ProbeResult, err error) {
	ctx, stop := context.WithTimeout(ctx, 25*time.Second)
	defer stop()
	start := time.Now()
	defer func() { result.TotalMS = time.Since(start).Milliseconds() }()
	// Synthetic generations have no billing identity or guaranteed usage.
	// In strict mode only the non-generating connectivity check is available.
	if p.Mode != "HEAD" {
		policy, e := op.CurrentSpendPolicy()
		if e != nil || policy.Paused || policy.Enforce {
			return result, errors.New("generation probes unavailable during spend protection")
		}
	}
	group, e := op.GroupGetEnabledMap(p.Group, ctx)
	if e != nil {
		return result, errors.New("unavailable group")
	}
	var it model.GroupItem
	for _, i := range group.Items {
		if i.ID == p.Member {
			it = i
			break
		}
	}
	ch, fixed, e := groupItemChannel(ctx, it)
	if e != nil || it.ID == 0 || p.Endpoint < 0 || p.Endpoint >= len(ch.BaseUrls) || p.KeyID <= 0 || fixed > 0 && fixed != p.KeyID {
		return result, errors.New("route unavailable")
	}
	key, ok := findPinnedChannelKey(ch, p.KeyID)
	if !ok {
		return result, errors.New("key unavailable")
	}
	base := strings.TrimRight(ch.BaseUrls[p.Endpoint].URL, "/")
	msg := map[string]any{"model": it.ModelName, "stream": p.Mode == "SSE", "messages": []map[string]string{{"role": "user", "content": "Reply OK"}}}
	if p.Mode == "WS" && group.GetResponsesWebsocketEnabled() && ch.Type == outbound.OutboundTypeOpenAIResponse {
		d, e := helper.ChannelWebsocketDialer(ch)
		if e != nil {
			return result, e
		}
		target, e := buildResponsesWebsocketURL(base, "")
		if e != nil {
			return result, e
		}
		conn, res, e := d.DialContext(ctx, target, buildResponsesWebsocketHeaders(nil, key.ChannelKey, ch.CustomHeader))
		if res != nil {
			result.Status = res.StatusCode
			defer res.Body.Close()
		}
		if e != nil {
			return result, nil
		}
		defer conn.Close()
		conn.SetReadLimit(1 << 20)
		deadline, _ := ctx.Deadline()
		_ = conn.SetReadDeadline(deadline)
		if conn.WriteJSON(map[string]any{"model": it.ModelName, "type": "response.create", "input": "Reply OK", "max_output_tokens": 128, "store": false}) != nil {
			return result, nil
		}
		for {
			var ev wsEnvelope
			if conn.ReadJSON(&ev) != nil {
				return result, nil
			}
			if ev.Type == "response.output_text.delta" && result.FirstMS == 0 {
				result.FirstMS = time.Since(start).Milliseconds()
			}
			if isResponsesWebsocketTerminalEvent(ev.Type) || ev.Type == "error" {
				result.OK = ev.Type == "response.completed"
				return result, nil
			}
		}
	}
	method := "POST"
	switch p.Mode {
	case "HEAD":
		method = "HEAD"
		msg = nil
	case "HTTP", "SSE":
		switch ch.Type {
		case outbound.OutboundTypeOpenAIChat:
			base += "/chat/completions"
			msg["max_completion_tokens"] = 128
		case outbound.OutboundTypeOpenAIResponse:
			base += "/responses"
			delete(msg, "messages")
			msg["input"] = "Reply OK"
			msg["store"] = false
			msg["max_output_tokens"] = 128
		case outbound.OutboundTypeAnthropic:
			base += "/messages"
			msg["max_tokens"] = 128
		case outbound.OutboundTypeGemini:
			base += "/models/" + url.PathEscape(strings.TrimPrefix(it.ModelName, "models/")) + ":"
			if p.Mode == "SSE" {
				base += "streamGenerateContent?alt=sse"
			} else {
				base += "generateContent"
			}
			msg = map[string]any{"contents": []any{map[string]any{"parts": []any{map[string]string{"text": "Reply OK"}}}}, "generationConfig": map[string]int{"maxOutputTokens": 128}}
		default:
			return result, errors.New("unsupported probe")
		}
	default:
		return result, errors.New("unsupported probe")
	}
	var data []byte
	if msg != nil {
		data, _ = json.Marshal(msg)
	}
	req, e := http.NewRequestWithContext(ctx, method, base, bytes.NewReader(data))
	if e != nil {
		return result, e
	}
	if method != "HEAD" {
		req.Header.Set("Content-Type", "application/json")
		switch ch.Type {
		case outbound.OutboundTypeAnthropic:
			req.Header.Set("x-api-key", key.ChannelKey)
			req.Header.Set("anthropic-version", "2023-06-01")
		case outbound.OutboundTypeGemini:
			req.Header.Set("x-goog-api-key", key.ChannelKey)
		default:
			req.Header.Set("Authorization", "Bearer "+key.ChannelKey)
		}
		for _, hdr := range ch.CustomHeader {
			req.Header.Set(hdr.HeaderKey, hdr.HeaderValue)
		}
	}
	client, e := helper.ChannelHttpClient(ch)
	if e != nil {
		return result, e
	}
	res, e := client.Do(req)
	if e != nil {
		return result, nil
	}
	defer res.Body.Close()
	result.Status = res.StatusCode
	if method == "HEAD" {
		result.OK = res.StatusCode < 500
		return result, nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return result, nil
	}
	limited := io.LimitReader(res.Body, 1<<20)
	if p.Mode == "SSE" {
		scan := bufio.NewScanner(limited)
		for scan.Scan() {
			line := scan.Text()
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(line[5:])
			var event struct {
				Type       string
				Error      any
				Candidates []struct{ FinishReason string }
			}
			if data != "[DONE]" && json.Unmarshal([]byte(data), &event) != nil {
				continue
			}
			if event.Type == "response.failed" || event.Type == "error" || event.Error != nil {
				return result, nil
			}
			if result.FirstMS == 0 {
				result.FirstMS = time.Since(start).Milliseconds()
			}
			if data == "[DONE]" || event.Type == "response.completed" || event.Type == "message_stop" || len(event.Candidates) > 0 && event.Candidates[0].FinishReason != "" {
				result.OK = true
				break
			}
		}
	} else {
		var obj map[string]any
		result.OK = json.NewDecoder(limited).Decode(&obj) == nil && obj != nil && obj["error"] == nil && (obj["choices"] != nil || obj["output"] != nil || obj["content"] != nil || obj["candidates"] != nil)
	}
	return result, nil
}
