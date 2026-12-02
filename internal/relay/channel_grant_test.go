package relay

import (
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

func TestChannelGrantsSelectProtocolAndFailOverBetweenKeys(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	apiKey := createRelayTestAPIKey(t, ctx)
	type call struct{ Path, Auth string }
	calls := make(chan call, 8)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls <- call{req.URL.Path, req.Header.Get("Authorization")}
		w.Header().Set("Content-Type", "application/json")
		if req.Header.Get("Authorization") == "Bearer main" {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"message":"limited"}}`)
			return
		}
		if req.URL.Path == "/v1/responses" {
			_, _ = io.WriteString(w, `{"id":"resp_grant","object":"response","status":"completed","output":[]}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"chatcmpl-grant","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()

	channel := &dbmodel.Channel{
		Name: "shared-grants", Type: outbound.OutboundTypeAnthropic, Enabled: true,
		BaseUrls: []dbmodel.BaseUrl{{URL: upstream.URL + "/v1"}},
		Keys:     []dbmodel.ChannelKey{{Enabled: true, ChannelKey: "main"}, {Enabled: true, ChannelKey: "backup"}},
	}
	if err := op.ChannelCreate(channel, ctx); err != nil {
		t.Fatal(err)
	}
	makeGrant := func(keyIndex int, model string, protocol outbound.OutboundType) dbmodel.ChannelGrant {
		t.Helper()
		grant := dbmodel.ChannelGrant{ChannelID: channel.ID, ChannelKeyID: channel.Keys[keyIndex].ID, ModelName: model, OutboundType: protocol}
		if err := op.ChannelGrantCreate(ctx, &grant); err != nil {
			t.Fatal(err)
		}
		return grant
	}
	main := makeGrant(0, "upstream-chat", outbound.OutboundTypeOpenAIChat)
	backup := makeGrant(1, "upstream-chat", outbound.OutboundTypeOpenAIChat)
	responses := makeGrant(1, "upstream-responses", outbound.OutboundTypeOpenAIResponse)
	groups := []dbmodel.Group{
		{Name: "grant-chat", Mode: dbmodel.GroupModeFailover, Items: []dbmodel.GroupItem{{ChannelGrantID: main.ID, Priority: 1}, {ChannelGrantID: backup.ID, Priority: 2}}},
		{Name: "grant-responses", Mode: dbmodel.GroupModeFailover, Items: []dbmodel.GroupItem{{ChannelGrantID: responses.ID, Priority: 1}}},
	}
	for i := range groups {
		if err := op.GroupCreate(&groups[i], ctx); err != nil {
			t.Fatal(err)
		}
	}
	forward := func(path string, typ inbound.InboundType, body string) {
		t.Helper()
		writer := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(writer)
		c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set("api_key_id", apiKey.ID)
		Handler(typ, c)
		if writer.Code != http.StatusOK {
			t.Fatalf("relay returned %d: %s", writer.Code, writer.Body)
		}
	}
	forward("/v1/chat/completions", inbound.InboundTypeOpenAIChat, `{"model":"grant-chat","messages":[{"role":"user","content":"hi"}]}`)
	entry := lastRelayLog(t, ctx)
	if len(entry.Attempts) != 2 || entry.Attempts[0].ChannelGrantID != main.ID || entry.Attempts[1].ChannelGrantID != backup.ID {
		t.Fatalf("grant attempts were not recorded: %+v", entry.Attempts)
	}
	forward("/v1/responses", inbound.InboundTypeOpenAIResponse, `{"model":"grant-responses","input":"hi"}`)
	preferred := makeGrant(0, "upstream-responses", outbound.OutboundTypeOpenAIResponse)
	if err := op.GroupItemAdd(&dbmodel.GroupItem{GroupID: groups[1].ID, ChannelGrantID: preferred.ID, Priority: 0}, ctx); err != nil {
		t.Fatal(err)
	}
	if err := op.ChannelKeyUpdate(channel.Keys[0], 0); err != nil {
		t.Fatal(err)
	}
	forward("/v1/responses", inbound.InboundTypeOpenAIResponse, `{"model":"grant-responses","input":"continue","previous_response_id":"resp_grant"}`)
	for index, want := range []call{{"/v1/chat/completions", "Bearer main"}, {"/v1/chat/completions", "Bearer backup"}, {"/v1/responses", "Bearer backup"}, {"/v1/responses", "Bearer backup"}} {
		select {
		case got := <-calls:
			if got != want {
				t.Errorf("call %d = %+v, want %+v", index, got, want)
			}
		default:
			t.Fatalf("upstream call %d missing", index)
		}
	}
	if len(calls) != 0 {
		t.Fatal("unexpected upstream retry from the pinned route")
	}
	if _, err := op.ChannelUpdate(&dbmodel.ChannelUpdateRequest{ID: channel.ID, KeysToDelete: []int{channel.Keys[0].ID}}, ctx); err != nil {
		t.Fatal(err)
	}
	updated, err := op.GroupGet(groups[0].ID, ctx)
	if err != nil || len(updated.Items) != 1 || updated.Items[0].ChannelGrantID != backup.ID {
		t.Fatalf("key deletion must remove only matching grants: %+v, %v", updated, err)
	}
}
