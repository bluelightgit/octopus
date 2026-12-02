package relay

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	dbmodel "github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/transformer/inbound"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
)

func TestRelayHandlerAppliesChannelParameterOverride(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	apiKey := createRelayTestAPIKey(t, ctx)
	received := make(chan map[string]json.RawMessage, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid upstream payload", http.StatusBadRequest)
			return
		}
		received <- payload
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-override","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	channel := createRelayTestChannel(t, ctx, "parameter-override", outbound.OutboundTypeOpenAIChat, upstream.URL+"/v1")
	createRelayTestGroupItem(t, ctx, "param-test", channel.ID, "param-upstream")
	clientBody := []byte(`{"model":"param-test","stream":false,"messages":[{"role":"user","content":"hello"}],"temperature":0.9}`)

	for _, test := range []struct {
		name        string
		override    string
		temperature string
		limit       string
	}{
		{"valid", `{"temperature":0.2,"limit":9007199254740993,"model":"other","stream":true}`, "0.2", "9007199254740993"},
		{"malformed", `{"temperature":`, "0.9", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := op.ChannelUpdate(&dbmodel.ChannelUpdateRequest{ID: channel.ID, ParamOverride: &test.override}, ctx); err != nil {
				t.Fatal(err)
			}
			writer := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(writer)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(clientBody))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Set("api_key_id", apiKey.ID)
			Handler(inbound.InboundTypeOpenAIChat, c)
			if writer.Code != http.StatusOK {
				t.Fatalf("relay returned %d: %s", writer.Code, writer.Body)
			}
			select {
			case payload := <-received:
				for key, want := range map[string]string{"model": `"param-upstream"`, "stream": "false", "temperature": test.temperature, "limit": test.limit} {
					if got := string(payload[key]); got != want {
						t.Errorf("upstream %s = %s, want %s", key, got, want)
					}
				}
			default:
				t.Fatal("request was not forwarded")
			}
			if req := lastRelayLog(t, ctx).RequestContent; req != string(clientBody) {
				t.Fatalf("logged client body = %q, want %q", req, clientBody)
			}
		})
	}
}

func TestChannelParameterOverridePreservesResponsesState(t *testing.T) {
	requestBody := []byte(`{"input":"hello","previous_response_id":"resp_original","conversation":"conv_original"}`)
	request, err := http.NewRequest(http.MethodPost, "https://provider.example/v1/responses", bytes.NewReader(requestBody))
	if err != nil {
		t.Fatal(err)
	}
	override := `{"input":"different","previous_response_id":"resp_other","conversation":"conv_other","instructions":"be brief"}`
	if err := applyChannelParameterOverride(request, override, outbound.OutboundTypeOpenAIResponse); err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(request.Body)
	if err != nil {
		t.Fatal(err)
	}
	_ = request.Body.Close()
	replay, err := request.GetBody()
	if err != nil {
		t.Fatal(err)
	}
	defer replay.Close()
	replayed, err := io.ReadAll(replay)
	if err != nil || !bytes.Equal(replayed, body) || request.ContentLength != int64(len(body)) {
		t.Fatalf("HTTP body metadata does not match the override: replay error=%v, content length=%d, bytes=%d", err, request.ContentLength, len(body))
	}
	var payload map[string]string
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"input": "hello", "previous_response_id": "resp_original", "conversation": "conv_original", "instructions": "be brief"} {
		if got := payload[key]; got != want {
			t.Errorf("upstream %s = %q, want %q", key, got, want)
		}
	}
}
