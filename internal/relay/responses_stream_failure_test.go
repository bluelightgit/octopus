package relay

import (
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

func TestRelayHandlerResponsesStreamFailure(t *testing.T) {
	const failure = `{"type":"response.failed","response":{"id":"resp_failed","status":"failed","error":{"code":"server_error"}}}`
	const encryptedFailure = `{"type":"error","message":"Encrypted content could not be verified"}`
	for _, test := range []struct {
		name         string
		delta        string
		failureEvent string
		continuation bool
		wantRetries  int32
	}{
		{name: "before output", failureEvent: failure, wantRetries: 1},
		{name: "after output", delta: "first output", failureEvent: failure},
		{name: "invalid continuation", failureEvent: encryptedFailure, continuation: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := setupRelayTestEnv(t)
			apiKey := createRelayTestAPIKey(t, ctx)
			first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_failed\",\"status\":\"in_progress\"}}\n\n")
				_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\""+test.delta+"\"}\n\n")
				_, _ = io.WriteString(w, "data: "+test.failureEvent+"\n\n")
			}))
			defer first.Close()
			var retryCalls atomic.Int32
			fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				retryCalls.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"fallback output\"}\n\n")
				_, _ = io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_ok\",\"status\":\"completed\"}}\n\n")
			}))
			defer fallback.Close()
			firstChannel := createRelayTestChannel(t, ctx, "failing-stream", outbound.OutboundTypeOpenAIResponse, first.URL+"/v1")
			fallbackChannel := createRelayTestChannel(t, ctx, "working-stream", outbound.OutboundTypeOpenAIResponse, fallback.URL+"/v1")
			group := &dbmodel.Group{
				Name:                    "stream-failure-test",
				Mode:                    dbmodel.GroupModeFailover,
				PreferredProtocolFamily: dbmodel.GroupProtocolFamilyOpenAIResponses,
				RouteAffinityMode:       dbmodel.GroupRouteAffinityModeOff,
			}
			clientBody := `{"model":"stream-failure-test","stream":true,"input":"hello"}`
			if test.continuation {
				group.RouteAffinityMode = dbmodel.GroupRouteAffinityModeAuto
				clientBody = `{"model":"stream-failure-test","stream":true,"input":"hello","previous_response_id":"resp_previous"}`
			}
			if err := op.GroupCreate(group, ctx); err != nil {
				t.Fatal(err)
			}
			for i, channel := range []*dbmodel.Channel{firstChannel, fallbackChannel} {
				if err := op.GroupItemAdd(&dbmodel.GroupItem{GroupID: group.ID, ChannelID: channel.ID, ModelName: "upstream", Priority: i + 1, Weight: 1}, ctx); err != nil {
					t.Fatal(err)
				}
			}

			writer := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(writer)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(clientBody))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Set("api_key_id", apiKey.ID)
			Handler(inbound.InboundTypeOpenAIResponse, c)

			body := writer.Body.String()
			wantStatus := http.StatusOK
			if test.continuation {
				wantStatus = http.StatusBadGateway
			}
			if writer.Code != wantStatus || retryCalls.Load() != test.wantRetries {
				t.Fatalf("status=%d, fallback calls=%d, body=%q", writer.Code, retryCalls.Load(), body)
			}
			entry := lastRelayLog(t, ctx)
			if test.continuation {
				if !strings.HasPrefix(writer.Header().Get("Content-Type"), "application/json") || !strings.Contains(entry.Error, "Encrypted content could not be verified") || entry.TotalAttempts != 1 {
					t.Fatalf("unexpected continuation result: headers=%v, error=%q, attempts=%d", writer.Header(), entry.Error, entry.TotalAttempts)
				}
			} else if test.wantRetries == 1 {
				if strings.Contains(body, "resp_failed") || !strings.Contains(body, "fallback output") || entry.Error != "" || entry.TotalAttempts != 2 {
					t.Fatalf("unexpected fallback result: body=%q, error=%q, attempts=%d", body, entry.Error, entry.TotalAttempts)
				}
			} else if !strings.Contains(body, test.delta) || !strings.Contains(body, failure) || strings.Count(body, `"type":"response.failed"`) != 1 || !strings.Contains(entry.Error, "server_error") {
				t.Fatalf("expected a single upstream failure after output: body=%q, error=%q", body, entry.Error)
			}
		})
	}
}

func TestResponsesToolEventsDoNotDisappear(t *testing.T) {
	for _, kind := range []string{"response.web_search_call.searching", "response.custom_tool_call_input.delta", "response.custom_tool_call_input.done", "response.future.event"} {
		p := inspectResponsesEvent(`{"type":"` + kind + `","delta":"abc"}`)
		if !p.Forward && !p.Meaningful && !p.KeepAlive {
			t.Fatalf("lost %s", kind)
		}
	}
}
