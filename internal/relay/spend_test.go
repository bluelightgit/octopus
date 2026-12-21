package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/transformer/inbound"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func TestGatewayBudgetAdmissionAndClientIP(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	k := createRelayTestAPIKey(t, ctx)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"chatcmpl-fixture","object":"chat.completion","model":"metered-fixture","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":8,"completion_tokens":3,"total_tokens":11}}`)
	}))
	defer srv.Close()
	ch := createRelayTestChannel(t, ctx, "chat", outbound.OutboundTypeOpenAIChat, srv.URL+"/v1")
	createRelayTestGroupItem(t, ctx, "budget-test", ch.ID, "metered-fixture")
	g := gin.New()
	if err := g.SetTrustedProxies([]string{"127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	g.POST("/v1/chat/completions", func(c *gin.Context) {
		c.Set("api_key_id", k.ID)
		Handler(inbound.InboundTypeOpenAIChat, c)
	})
	call := func(stream bool, expected int) {
		t.Helper()
		flag := "false"
		if stream {
			flag = "true"
		}
		r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"budget-test","messages":[{"role":"user","content":"ok"}],"max_tokens":3,"stream":`+flag+"}"))
		r.RemoteAddr = "127.0.0.1:5515"
		r.Header.Set("X-Forwarded-For", "2001:db8::48")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		if w.Code != expected {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	p := op.SpendPolicy{Enforce: true, BlockUnpriced: true}
	update := func() {
		t.Helper()
		if err := op.SetSpendPolicy(p); err != nil {
			t.Fatal(err)
		}
	}
	update()
	call(true, 429)
	if err := op.LLMCreate(model.LLMInfo{Name: "metered-fixture", LLMPrice: model.LLMPrice{Input: 1, Output: 2}}, ctx); err != nil {
		t.Fatal(err)
	}
	p.Global.Daily = .000001
	update()
	call(false, 429)
	p.Global.Daily = 1
	p.Channels = map[int]op.BudgetCap{ch.ID: {Monthly: .000001}}
	update()
	call(true, 429)
	p.Enforce = false
	update()
	call(false, 200)
	report, err := op.BudgetReport(ctx)
	if err != nil || report.Global.Daily < .0000139 || report.Global.Daily > .0000141 || report.Global.Pending != 0 || report.Channels[ch.ID].Daily != report.Global.Daily {
		t.Fatal("wrong settlement", report, err)
	}
	if lastRelayLog(t, ctx).ClientIP != "2001:db8::48" {
		t.Fatal("reverse proxy address not propagated")
	}
	p.Paused = true
	update()
	call(false, 429)
	if calls.Load() != 1 {
		t.Fatal("a rejected request reached the upstream")
	}
}

func TestSpendPauseCheckedOnSubsequentWebsocketTurns(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	k := createRelayTestAPIKey(t, ctx)
	var calls atomic.Int32
	upgrade := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := upgrade.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			if _, _, e := c.ReadMessage(); e != nil {
				return
			}
			calls.Add(1)
			_ = c.WriteJSON(map[string]any{"type": "response.completed", "response": map[string]any{"id": "resp_guard", "usage": map[string]int{"input_tokens": 8, "output_tokens": 2}}})
		}
	}))
	defer srv.Close()
	ch := createRelayTestChannel(t, ctx, "native", outbound.OutboundTypeOpenAIResponse, srv.URL)
	g := createResponsesWebsocketGroup(t, ctx, "guard", true)
	if err := op.GroupItemAdd(&model.GroupItem{GroupID: g.ID, ChannelID: ch.ID, ModelName: "native"}, ctx); err != nil {
		t.Fatal(err)
	}
	gateway := newResponsesWebsocketTestServer(k.ID, "guard")
	defer gateway.Close()
	c, _, err := websocket.DefaultDialer.Dial(websocketURLFromHTTP(gateway.URL), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	turn := func() error {
		if err := c.WriteJSON(map[string]string{"type": "response.create", "model": "guard", "input": "one"}); err != nil {
			return err
		}
		_, _, e := c.ReadMessage()
		return e
	}
	if err := turn(); err != nil {
		t.Fatal(err)
	}
	if err := op.SetSpendPolicy(op.SpendPolicy{Paused: true}); err != nil {
		t.Fatal(err)
	}
	if err := turn(); err == nil || calls.Load() != 1 {
		t.Fatal("new turn not stopped", err, calls.Load())
	}
}
