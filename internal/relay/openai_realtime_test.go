package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bluelightgit/octopus/internal/conf"
	dbmodel "github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/server/middleware"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func TestOpenAIRealtimeAuthenticatesRoutesAndProxiesAudio(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	enableMediaArchiveForTest(t)
	limit := 1
	key := dbmodel.APIKey{
		Name: "realtime test", APIKey: "sk-" + conf.APP_NAME + "-realtime-test", Enabled: true,
		SupportedModels: "realtime-alias", MediaDailyLimit: &limit,
	}
	if err := op.APIKeyCreate(&key, ctx); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	upgrader := websocket.Upgrader{}
	disconnected := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/realtime" || r.URL.Query().Get("model") != "voice-upstream" || r.URL.Query().Get("unused") != "" {
			t.Errorf("unexpected provider URL: %s", r.URL)
		}
		if r.Header.Get("Cookie") != "" {
			t.Error("client cookies forwarded to provider")
		}
		if r.Header.Get("Authorization") == "Bearer voice-limited" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if r.Header.Get("Authorization") != "Bearer voice-good" {
			t.Error("provider authorization did not use the selected key")
		}
		upstreamConn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer close(disconnected)
		defer upstreamConn.Close()
		_ = upstreamConn.SetReadDeadline(time.Now().Add(4 * time.Second))
		if err := upstreamConn.WriteMessage(websocket.TextMessage, []byte(`{"type":"session.created"}`)); err != nil {
			t.Error(err)
			return
		}
		for range 2 {
			_, payload, err := upstreamConn.ReadMessage()
			if err != nil || string(payload) != `{"type":"input_audio_buffer.append","audio":"private-input"}` {
				t.Errorf("client audio was not forwarded: %v", err)
				return
			}
			for _, event := range []string{
				`{"type":"response.output_audio.delta","delta":"private-output"}`,
				`{"type":"response.done","response":{"usage":{"input_tokens":3,"output_tokens":7,"total_tokens":10}}}`,
			} {
				if err := upstreamConn.WriteMessage(websocket.TextMessage, []byte(event)); err != nil {
					t.Error(err)
					return
				}
			}
		}
		if _, _, err := upstreamConn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
			t.Errorf("provider did not receive the client's close frame: %v", err)
		}
	}))
	defer upstream.Close()
	channel := dbmodel.Channel{
		Name: "voice provider", Type: outbound.OutboundTypeOpenAIResponse, Enabled: true, BaseUrls: []dbmodel.BaseUrl{{URL: upstream.URL + "/v1"}},
		Keys: []dbmodel.ChannelKey{{Enabled: true, ChannelKey: "voice-limited"}, {Enabled: true, ChannelKey: "voice-good"}},
	}
	if err := op.ChannelCreate(&channel, ctx); err != nil {
		t.Fatal(err)
	}
	grants := createOpenAIGrantGroup(t, ctx, &channel, "realtime-alias", "voice-upstream", outbound.OutboundTypeOpenAIRealtime)
	engine := gin.New()
	engine.GET("/v1/realtime", middleware.APIKeyAuth(), HandleOpenAIRealtime)
	server := httptest.NewServer(engine)
	defer server.Close()
	dialer := websocket.Dialer{HandshakeTimeout: 4 * time.Second}
	url := websocketURLFromHTTP(server.URL) + "/v1/realtime"
	headers := http.Header{"Authorization": {"Bearer " + key.APIKey}, "Cookie": {"test=private"}}
	assertDenied := func(suffix string, requestHeaders http.Header, want int) {
		t.Helper()
		conn, response, err := dialer.Dial(url+suffix, requestHeaders)
		if conn != nil {
			_ = conn.Close()
		}
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		if err == nil || response == nil || response.StatusCode != want {
			t.Fatalf("handshake should fail with %d, got %v %v", want, response, err)
		}
	}
	assertDenied("?model=realtime-alias", nil, http.StatusUnauthorized)
	assertDenied("?model=denied", headers, http.StatusBadRequest)
	if calls.Load() != 0 {
		t.Fatal("rejected handshake reached the provider")
	}
	conn, _, err := dialer.Dial(url+"?model=realtime-alias&unused=client-only", headers)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(4 * time.Second))
	readEvent := func(want string) {
		t.Helper()
		_, payload, err := conn.ReadMessage()
		if err != nil || !strings.Contains(string(payload), want) {
			t.Fatalf("missing %s: %s %v", want, payload, err)
		}
	}
	readEvent("session.created")
	for range 2 {
		if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"input_audio_buffer.append","audio":"private-input"}`)); err != nil {
			t.Fatal(err)
		}
		readEvent("private-output")
		readEvent("response.done")
	}
	assertDenied("?model=realtime-alias", headers, http.StatusTooManyRequests)
	if err := conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-disconnected:
	case <-time.After(4 * time.Second):
		t.Fatal("provider session remained open")
	}
	entry := waitForLatestRelayLog(t, ctx)
	if calls.Load() != 2 || len(entry.Attempts) != 2 || entry.Attempts[0].ChannelGrantID != grants[0].ID || entry.Attempts[1].ChannelGrantID != grants[1].ID || entry.Error != "" {
		t.Fatalf("unexpected Realtime attempts: calls=%d log=%+v", calls.Load(), entry)
	}
	requestLog, responseLog := readMediaLog(t, entry)
	if entry.ActualModelName != "voice-upstream" || requestLog.Transport != "websocket" || requestLog.Frames != 2 || !responseLog.AudioOutput || responseLog.CompletedTurns != 2 || strings.Contains(entry.RequestContent, "private-input") || strings.Contains(entry.ResponseContent, "private-output") || entry.InputTokens != 6 || entry.OutputTokens != 14 || entry.Cost != 0 {
		t.Fatalf("unexpected Realtime usage or body captures: %+v", entry)
	}
	requests := readArchivedMessages(t, entry, "request")
	responses := readArchivedMessages(t, entry, "response")
	if len(requests) != 2 || string(requests[0]) != `{"type":"input_audio_buffer.append","audio":"private-input"}` || len(responses) != 5 || string(responses[1]) != `{"type":"response.output_audio.delta","delta":"private-output"}` {
		t.Fatal("Realtime archive lost message boundaries or original payload bytes")
	}
}

func TestResponsesWebsocketChecksMediaQuotaOnLaterFrames(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	enableMediaArchiveForTest(t)
	key := createRelayTestAPIKey(t, ctx)
	var frames atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(4 * time.Second))
		for {
			_, payload, err := conn.ReadMessage()
			if err != nil {
				return
			}
			frames.Add(1)
			if !strings.Contains(string(payload), `"model":"provider-ws"`) {
				t.Errorf("Responses WebSocket used the wrong upstream model: %s", payload)
			}
			if strings.Contains(string(payload), "image_generation") {
				if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.image_generation_call.partial_image","partial_image_b64":"private"}`)); err != nil {
					t.Error(err)
					return
				}
			}
			if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.completed"}`)); err != nil {
				t.Error(err)
				return
			}
		}
	}))
	defer upstream.Close()
	channel := createRelayTestChannel(t, ctx, "responses media test", outbound.OutboundTypeOpenAIResponse, upstream.URL+"/v1")
	group := createResponsesWebsocketGroup(t, ctx, "responses-ws-media", true)
	if err := op.GroupItemAdd(&dbmodel.GroupItem{GroupID: group.ID, ChannelID: channel.ID, ModelName: "provider-ws"}, ctx); err != nil {
		t.Fatal(err)
	}
	engine := gin.New()
	engine.GET("/v1/responses", func(c *gin.Context) {
		c.Set("api_key_id", key.ID)
		c.Set("media_daily_limit", 1)
		HandleResponsesWebsocket(c)
	})
	server := httptest.NewServer(engine)
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial(websocketURLFromHTTP(server.URL)+"/v1/responses", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(4 * time.Second))
	const text = `{"type":"response.create","model":"responses-ws-media","input":"text"}`
	const image = `{"type":"response.create","model":"responses-ws-media","tools":[{"type":"image_generation"}],"input":"generate"}`
	for index, frame := range []string{text, image, image} {
		if err := conn.WriteMessage(websocket.TextMessage, []byte(frame)); err != nil {
			t.Fatal(err)
		}
		_, payload, err := conn.ReadMessage()
		if index == 2 {
			if !websocket.IsCloseError(err, websocket.ClosePolicyViolation) {
				t.Fatalf("repeated image request exceeded quota: %s %v", payload, err)
			}
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if index == 1 {
			if !strings.Contains(string(payload), "partial_image") {
				t.Fatalf("lost image preview: %s", payload)
			}
			if _, _, err := conn.ReadMessage(); err != nil {
				t.Fatal(err)
			}
		}
	}
	entry := waitForLatestRelayLog(t, ctx)
	requestLog, responseLog := readMediaLog(t, entry)
	if frames.Load() != 2 || requestLog.Parameters["tool"] != "image_generation" || responseLog.PartialImages != 1 || strings.Contains(entry.ResponseContent, "private") || len(entry.Attempts) != 1 || entry.Attempts[0].Status != dbmodel.AttemptSuccess {
		t.Fatalf("unexpected quota or media body handling: forwarded=%d log=%+v", frames.Load(), entry)
	}
	requests := readArchivedMessages(t, entry, "request")
	if len(requests) != 1 || string(requests[0]) != image {
		t.Fatal("media archive must only contain its own generation")
	}
	logs, err := op.RelayLogList(ctx, op.RelayLogFilter{}, 0, 1, 10)
	if err != nil || len(logs) != 2 || logs[1].RequestContent != text || logs[1].MediaBodySummary {
		t.Fatal("first text turn should be recorded separately")
	}
}

func readArchivedMessages(t *testing.T, entry dbmodel.RelayLog, kind string) [][]byte {
	t.Helper()
	if entry.RequestBodyEncoding != dbmodel.RelayLogWebSocketEncoding || entry.ResponseBodyEncoding != dbmodel.RelayLogWebSocketEncoding {
		t.Fatal("WebSocket originals were not recorded as JSON Lines")
	}
	decoder := json.NewDecoder(bytes.NewReader(readMediaArchive(t, entry.ID, kind)))
	var messages [][]byte
	for {
		var frame struct {
			MessageType int    `json:"message_type"`
			Payload     []byte `json:"payload_base64"`
		}
		err := decoder.Decode(&frame)
		if errors.Is(err, io.EOF) {
			return messages
		}
		if err != nil || frame.MessageType != websocket.TextMessage {
			t.Fatalf("invalid archived WebSocket frame: type=%d error=%v", frame.MessageType, err)
		}
		messages = append(messages, frame.Payload)
	}
}
