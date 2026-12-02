package relay

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	dbmodel "github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/transformer/inbound"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
)

func TestChannelModelProtocolsRouteTextAndMedia(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	key := createRelayTestAPIKey(t, ctx)
	type upstreamCall struct{ path, model, credential string }
	calls := make(chan upstreamCall, 10)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("invalid upstream body: %v", err)
		}
		calls <- upstreamCall{r.URL.Path, body.Model, r.Header.Get("Authorization")}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/chat/completions":
			_, _ = io.WriteString(w, `{"id":"chat_model_protocol","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
		case "/v1/responses":
			_, _ = io.WriteString(w, `{"id":"resp_model_protocol","object":"response","status":"completed","output":[]}`)
		case "/v1/images/generations":
			_, _ = io.WriteString(w, `{"data":[{"b64_json":"image"}]}`)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer upstream.Close()
	channel := &dbmodel.Channel{
		Name: "mixed protocol channel", Type: outbound.OutboundTypeOpenAIResponse, Enabled: true,
		BaseUrls: []dbmodel.BaseUrl{{URL: upstream.URL + "/v1"}},
		Keys:     []dbmodel.ChannelKey{{Enabled: true, ChannelKey: "main"}, {Enabled: true, ChannelKey: "pinned"}},
		Model:    "text-default,text-chat", CustomModel: "native-image",
		ModelProtocols: map[string]outbound.OutboundType{
			"text-chat":    outbound.OutboundTypeOpenAIChat,
			"native-image": outbound.OutboundTypeOpenAIImageGeneration,
		},
	}
	if err := op.ChannelCreate(channel, ctx); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"default", "text-default"}, {"chat", "text-chat"}, {"image", "native-image"}} {
		createRelayTestGroupItem(t, ctx, pair[0], channel.ID, pair[1])
	}
	for alias, protocol := range map[string]outbound.OutboundType{"pinned": dbmodel.ChannelGrantFollowModelProtocol, "fixed": outbound.OutboundTypeOpenAIResponse} {
		grant := dbmodel.ChannelGrant{ChannelID: channel.ID, ChannelKeyID: channel.Keys[1].ID, ModelName: "text-chat", OutboundType: protocol}
		if err := op.ChannelGrantCreate(ctx, &grant); err != nil {
			t.Fatal(err)
		}
		if err := op.GroupCreate(&dbmodel.Group{Name: alias, Items: []dbmodel.GroupItem{{ChannelGrantID: grant.ID}}}, ctx); err != nil {
			t.Fatal(err)
		}
	}

	forward := func(path, body string, handler func(*gin.Context), wantStatus int) {
		t.Helper()
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set("api_key_id", key.ID)
		handler(c)
		if recorder.Code != wantStatus {
			t.Fatalf("%s returned HTTP %d, want %d: %s", path, recorder.Code, wantStatus, recorder.Body)
		}
	}
	responses := func(c *gin.Context) { Handler(inbound.InboundTypeOpenAIResponse, c) }
	chat := func(c *gin.Context) { Handler(inbound.InboundTypeOpenAIChat, c) }
	images := func(c *gin.Context) { HandleOpenAIMedia(outbound.OutboundTypeOpenAIImageGeneration, c) }
	forward("/v1/responses", `{"model":"default","input":"hello"}`, responses, http.StatusOK)
	forward("/v1/chat/completions", `{"model":"chat","messages":[{"role":"user","content":"hello"}]}`, chat, http.StatusOK)
	forward("/v1/images/generations", `{"model":"image","prompt":"a cloud"}`, images, http.StatusOK)
	forward("/v1/images/generations", `{"model":"default","prompt":"a cloud"}`, images, http.StatusNotFound)
	forward("/v1/chat/completions", `{"model":"pinned","messages":[{"role":"user","content":"hello"}]}`, chat, http.StatusOK)
	forward("/v1/responses", `{"model":"fixed","input":"hello"}`, responses, http.StatusOK)
	clear := map[string]outbound.OutboundType{}
	if _, err := op.ChannelUpdate(&dbmodel.ChannelUpdateRequest{ID: channel.ID, ModelProtocols: &clear}, ctx); err != nil {
		t.Fatal(err)
	}
	forward("/v1/responses", `{"model":"chat","input":"hello"}`, responses, http.StatusOK)
	forward("/v1/responses", `{"model":"pinned","input":"hello"}`, responses, http.StatusOK)
	forward("/v1/images/generations", `{"model":"image","prompt":"a cloud"}`, images, http.StatusNotFound)
	for _, want := range []upstreamCall{
		{"/v1/responses", "text-default", "Bearer main"},
		{"/v1/chat/completions", "text-chat", "Bearer main"},
		{"/v1/images/generations", "native-image", "Bearer main"},
		{"/v1/chat/completions", "text-chat", "Bearer pinned"},
		{"/v1/responses", "text-chat", "Bearer pinned"},
		{"/v1/responses", "text-chat", "Bearer main"},
		{"/v1/responses", "text-chat", "Bearer pinned"},
	} {
		select {
		case got := <-calls:
			if got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
		default:
			t.Fatalf("missing upstream request %+v", want)
		}
	}
	if len(calls) != 0 {
		t.Fatal("unexpected upstream requests")
	}
}
