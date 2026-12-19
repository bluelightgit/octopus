package relay

import (
	"fmt"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/transformer/inbound"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSameChannelRecovery(t *testing.T) {
	for _, socket := range []bool{false, true} {
		t.Run(fmt.Sprint("ws=", socket), func(t *testing.T) {
			ctx := setupRelayTestEnv(t)
			apiKey := createRelayTestAPIKey(t, ctx)
			var mu sync.Mutex
			var calls []string
			serve := func(host string) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					auth := r.Header.Get("Authorization")
					mu.Lock()
					calls = append(calls, host+" "+auth)
					mu.Unlock()
					if auth == "Bearer first" {
						w.Header().Set("Retry-After", "45")
						http.Error(w, "limited", 429)
						return
					}
					if host == "a" {
						http.Error(w, "unavailable", 503)
						return
					}
					if socket {
						up := websocket.Upgrader{}
						conn, e := up.Upgrade(w, r, nil)
						if e != nil {
							return
						}
						defer conn.Close()
						_, payload, _ := conn.ReadMessage()
						if !strings.Contains(string(payload), `"temperature":0.25`) {
							t.Error("missing WS override")
						}
						_ = conn.WriteMessage(1, []byte(`{"type":"response.completed","response":{"id":"resp_test","status":"completed","usage":{"input_tokens":4,"output_tokens":1}}}`))
						return
					}
					data, _ := io.ReadAll(r.Body)
					if !strings.Contains(string(data), `"temperature":0.25`) {
						t.Error("missing HTTP override")
					}
					w.Header().Set("Content-Type", "application/json")
					io.WriteString(w, `{"id":"resp_test","status":"completed","object":"response","model":"actual","output":[],"usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5}}`)
				}
			}
			a := httptest.NewServer(serve("a"))
			defer a.Close()
			b := httptest.NewServer(serve("b"))
			defer b.Close()
			params := `{"temperature":0.25}`
			ch := &model.Channel{Name: "resilient", Enabled: true, ParamOverride: &params, Type: outbound.OutboundTypeOpenAIResponse, Keys: []model.ChannelKey{{Enabled: true, ChannelKey: "first"}, {Enabled: true, ChannelKey: "second", TotalCost: 1}}, BaseUrls: []model.BaseUrl{{URL: a.URL, Delay: 10}, {URL: b.URL, Delay: 20}}}
			if err := op.ChannelCreate(ch, ctx); err != nil {
				t.Fatal(err)
			}
			g := createResponsesWebsocketGroup(t, ctx, "alias", true)
			if err := op.GroupItemAdd(&model.GroupItem{GroupID: g.ID, ChannelID: ch.ID, ModelName: "actual"}, ctx); err != nil {
				t.Fatal(err)
			}
			if socket {
				server := newResponsesWebsocketTestServer(apiKey.ID, "alias")
				defer server.Close()
				ws, _, err := websocket.DefaultDialer.Dial(websocketURLFromHTTP(server.URL), nil)
				if err != nil {
					t.Fatal(err)
				}
				defer ws.Close()
				_ = ws.SetReadDeadline(time.Now().Add(4 * time.Second))
				_ = ws.WriteMessage(1, []byte(`{"type":"response.create","model":"alias","input":"hi"}`))
				if _, _, err = ws.ReadMessage(); err != nil {
					t.Fatal(err)
				}
			} else {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"alias","input":"hi","stream":false}`))
				c.Set("api_key_id", apiKey.ID)
				Handler(inbound.InboundTypeOpenAIResponse, c)
				if w.Code != 200 {
					t.Fatal(w.Code, w.Body.String())
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if strings.Join(calls, ",") != "a Bearer first,a Bearer second,b Bearer second" {
				t.Fatal(calls)
			}
			if stats := op.StatsChannelGet(ch.ID); stats.RequestSuccess != 1 || stats.RequestFailed != 2 {
				t.Fatal(stats)
			}
			if stats := op.StatsAPIKeyGet(apiKey.ID); stats.RequestSuccess != 1 || stats.RequestFailed != 0 || stats.InputToken != 4 {
				t.Fatal(stats)
			}
		})
	}
}
