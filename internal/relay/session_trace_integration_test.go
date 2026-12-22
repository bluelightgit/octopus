package relay

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	dbmodel "github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/transformer/inbound"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
)

func TestChatTraceStreamingToolCallSurvivesFailover(t *testing.T) {
	for _, mode := range []dbmodel.GroupRouteAffinityMode{dbmodel.GroupRouteAffinityModeAuto, dbmodel.GroupRouteAffinityModeStrict} {
		t.Run(string(mode), func(t *testing.T) {
			ctx := setupRelayTestEnv(t)
			key := createRelayTestAPIKey(t, ctx)
			name := "agent-" + newTraceID()
			var hits atomic.Int32
			first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if hits.Add(1) > 1 {
					http.Error(w, "temporarily unavailable", http.StatusBadGateway)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, `data: {"id":"chatcmpl-1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_lookup","type":"function","function":{"name":"lookup","arguments":"{"}}]}}]}

data: {"id":"chatcmpl-1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"}"}}]},"finish_reason":"tool_calls"}]}

data: [DONE]

`)
			}))
			defer first.Close()
			second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"chatcmpl-2","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"success"},"finish_reason":"stop"}]}`)
			}))
			defer second.Close()
			group := &dbmodel.Group{Name: name, Mode: dbmodel.GroupModeFailover, RouteAffinityMode: mode}
			if mode == dbmodel.GroupRouteAffinityModeStrict {
				group.SessionKeepTime = 600
			}
			if err := op.GroupCreate(group, ctx); err != nil {
				t.Fatal(err)
			}
			for i, srv := range []*httptest.Server{first, second} {
				channel := createRelayTestChannel(t, ctx, fmt.Sprintf("agent-%d", i), outbound.OutboundTypeOpenAIChat, srv.URL+"/v1")
				if err := op.GroupItemAdd(&dbmodel.GroupItem{GroupID: group.ID, ChannelID: channel.ID, ModelName: name, Priority: i + 1, Weight: 1}, ctx); err != nil {
					t.Fatal(err)
				}
			}
			engine := gin.New()
			engine.POST("/v1/chat/completions", func(c *gin.Context) {
				c.Set("api_key_id", key.ID)
				Handler(inbound.InboundTypeOpenAIChat, c)
			})
			call := func(stream bool, messages string) dbmodel.RelayLog {
				t.Helper()
				body, err := json.Marshal(gin.H{"model": name, "stream": stream, "messages": json.RawMessage(messages)})
				if err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(string(body)))
				req.Header.Set("Content-Type", "application/json")
				resp := httptest.NewRecorder()
				engine.ServeHTTP(resp, req)
				if resp.Code != 200 {
					t.Fatalf("chat HTTP %d: %s", resp.Code, resp.Body)
				}
				return lastRelayLog(t, ctx)
			}
			start := call(true, `[{"role":"system","content":"v1"},{"role":"user","content":"run lookup"}]`)
			// The rewritten system prompt precludes a route prefix match. A tool
			// trace alone must not activate strict pinning or suppress retries.
			next := call(false, `[{"role":"system","content":"v2"},{"role":"user","content":"run lookup"},{"role":"assistant","tool_calls":[{"id":"call_lookup","type":"function","function":{"name":"lookup","arguments":"{}"}}]},{"role":"tool","tool_call_id":"call_lookup","content":"done"}]`)
			if hits.Load() != 2 || next.ChannelId == start.ChannelId || next.TotalAttempts != 2 {
				t.Fatalf("expected fallback to another channel, hits=%d attempts=%d", hits.Load(), next.TotalAttempts)
			}
			if start.SessionTraceID == "" || start.SessionTraceID != next.SessionTraceID {
				t.Fatal("lost tool trace after channel failover")
			}
		})
	}
}
