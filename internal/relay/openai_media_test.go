package relay

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	dbmodel "github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/transformer/inbound"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
)

func createOpenAIGrantGroup(t *testing.T, ctx context.Context, channel *dbmodel.Channel, alias, modelName string, typ outbound.OutboundType) []dbmodel.ChannelGrant {
	t.Helper()
	group := dbmodel.Group{Name: alias, Mode: dbmodel.GroupModeFailover}
	grants := make([]dbmodel.ChannelGrant, 0, len(channel.Keys))
	for index, key := range channel.Keys {
		grant := dbmodel.ChannelGrant{ChannelID: channel.ID, ChannelKeyID: key.ID, ModelName: modelName, OutboundType: typ}
		if err := op.ChannelGrantCreate(ctx, &grant); err != nil {
			t.Fatal(err)
		}
		grants = append(grants, grant)
		group.Items = append(group.Items, dbmodel.GroupItem{ChannelGrantID: grant.ID, Priority: index + 1})
	}
	if err := op.GroupCreate(&group, ctx); err != nil {
		t.Fatal(err)
	}
	return grants
}

func TestOpenAIMediaRelaysImagePreviewAndRetriesRejectedKey(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	key := createRelayTestAPIKey(t, ctx)
	var upstreamCalls atomic.Int32
	finish := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		var payload struct {
			Model      string `json:"model"`
			Stream     bool   `json:"stream"`
			Complexity string `json:"complexity"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || r.URL.Path != "/provider/v1/images/generations" || payload.Model != "image-upstream" || !payload.Stream || payload.Complexity != "low" {
			t.Errorf("outbound image request: %s %+v %v", r.URL.Path, payload, err)
		}
		switch r.Header.Get("Authorization") {
		case "Bearer image-primary":
			w.WriteHeader(http.StatusTooManyRequests)
			return
		case "Bearer image-backup":
		default:
			t.Error("outbound request did not use the selected grant key")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-Id", "req-media-test")
		_, _ = io.WriteString(w, "data: {\"type\":\"image_generation.partial_image\",\"b64_json\":\"private-preview\"}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-finish:
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, `data: {"type":"image_generation.completed","b64_json":"`+strings.Repeat("x", 20000)+`","usage":{"input_tokens":3,"output_tokens":7,"total_tokens":10}}`+"\n\n")
	}))
	defer upstream.Close()
	channel := dbmodel.Channel{
		Name: "image provider", Enabled: true, BaseUrls: []dbmodel.BaseUrl{{URL: upstream.URL + "/provider/v1"}},
		Keys: []dbmodel.ChannelKey{{Enabled: true, ChannelKey: "image-primary"}, {Enabled: true, ChannelKey: "image-backup"}},
	}
	if err := op.ChannelCreate(&channel, ctx); err != nil {
		t.Fatal(err)
	}
	grants := createOpenAIGrantGroup(t, ctx, &channel, "image-alias", "image-upstream", outbound.OutboundTypeOpenAIImageGeneration)
	engine := gin.New()
	engine.POST("/v1/images/generations", func(c *gin.Context) {
		c.Set("api_key_id", key.ID)
		c.Set("media_daily_limit", 1)
		HandleOpenAIMedia(outbound.OutboundTypeOpenAIImageGeneration, c)
	})
	server := httptest.NewServer(engine)
	defer server.Close()
	client := &http.Client{Timeout: 4 * time.Second}
	post := func() *http.Response {
		t.Helper()
		response, err := client.Post(server.URL+"/v1/images/generations", "application/json", strings.NewReader(`{"model":"image-alias","stream":true,"complexity":"low","prompt":"private-prompt"}`))
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	response := post()
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	first, err := reader.ReadString('\n')
	close(finish)
	if err != nil || response.StatusCode != 200 || response.Header.Get("X-Request-Id") != "req-media-test" || !strings.Contains(first, "private-preview") {
		t.Fatalf("preview not streamed: status=%d first=%q error=%v", response.StatusCode, first, err)
	}
	completed, err := io.ReadAll(reader)
	if err != nil || !strings.Contains(string(completed), "image_generation.completed") {
		t.Fatalf("completed image not forwarded: %v", err)
	}
	denied := post()
	defer denied.Body.Close()
	if denied.StatusCode != http.StatusTooManyRequests || upstreamCalls.Load() != 2 {
		t.Fatalf("quota denial=%d, provider calls=%d", denied.StatusCode, upstreamCalls.Load())
	}
	entry := lastRelayLog(t, ctx)
	requestLog, responseLog := readMediaLog(t, entry)
	if requestLog.Parameters["prompt"] != "private-prompt" || requestLog.Parameters["complexity"] != "low" || requestLog.Endpoint != "/v1/images/generations" {
		t.Fatalf("unexpected image request summary: %+v", requestLog)
	}
	if responseLog.ImageCount != 1 || responseLog.PartialImages != 1 || responseLog.RequestID != "req-media-test" || strings.Contains(entry.ResponseContent, "private-preview") || entry.InputTokens != 3 || entry.OutputTokens != 7 || entry.Cost != 0 {
		t.Fatalf("unexpected media log bodies or usage: %+v", entry)
	}
	if reader, _, err := op.RelayLogBodyOpen(ctx, entry.ID, "request"); !errors.Is(err, op.ErrRelayLogBodyNotFound) {
		if reader != nil {
			reader.Close()
		}
		t.Fatalf("summary served as an original request body: %v", err)
	}
	if len(entry.Attempts) != 2 || entry.Attempts[0].ChannelGrantID != grants[0].ID || entry.Attempts[1].ChannelGrantID != grants[1].ID {
		t.Fatalf("unexpected media attempts: %+v", entry.Attempts)
	}
}

func TestOpenAIMediaDoesNotReplayUncertainRequest(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	key := createRelayTestAPIKey(t, ctx)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_ = conn.Close()
	}))
	defer upstream.Close()
	channel := dbmodel.Channel{
		Name: "uncertain", Enabled: true, BaseUrls: []dbmodel.BaseUrl{{URL: upstream.URL}},
		Keys: []dbmodel.ChannelKey{{Enabled: true, ChannelKey: "a"}, {Enabled: true, ChannelKey: "b"}},
	}
	if err := op.ChannelCreate(&channel, ctx); err != nil {
		t.Fatal(err)
	}
	createOpenAIGrantGroup(t, ctx, &channel, "image-alias", "image-upstream", outbound.OutboundTypeOpenAIImageGeneration)
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"image-alias"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("api_key_id", key.ID)
	HandleOpenAIMedia(outbound.OutboundTypeOpenAIImageGeneration, c)
	if response.Code != http.StatusBadGateway || calls.Load() != 1 {
		t.Fatalf("status=%d calls=%d", response.Code, calls.Load())
	}
}

func TestOpenAIMediaEditsPreserveJSONReferencesAndRepeatedImages(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	key := createRelayTestAPIKey(t, ctx)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/images/edits" {
			t.Errorf("wrong image edit route: %s", r.URL.Path)
		}
		if r.Header.Get("Content-Type") == "application/json" {
			var body struct {
				Model  string `json:"model"`
				Images []struct {
					FileID string `json:"file_id"`
				} `json:"images"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "image-upstream" || len(body.Images) != 1 || body.Images[0].FileID != "file_image" {
				t.Errorf("lost JSON edit fields: %+v %v", body, err)
			}
		} else {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("failed to read multipart image edits: %v", err)
				return
			}
			defer r.MultipartForm.RemoveAll()
			images := r.MultipartForm.File["image[]"]
			if r.FormValue("model") != "image-upstream" || len(images) != 2 || images[0].Filename != "a.png" || images[1].Filename != "b.png" || len(r.MultipartForm.File["mask"]) != 1 {
				t.Error("lost or misordered multipart image fields")
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"b64_json":"edited"}]}`)
	}))
	defer upstream.Close()
	channel := createRelayTestChannel(t, ctx, "edit image", outbound.OutboundTypeOpenAIChat, upstream.URL)
	createOpenAIGrantGroup(t, ctx, channel, "edit-alias", "image-upstream", outbound.OutboundTypeOpenAIImageEdit)
	var payload strings.Builder
	writer := multipart.NewWriter(&payload)
	if err := writer.WriteField("model", "edit-alias"); err != nil {
		t.Fatal(err)
	}
	for _, part := range [][2]string{{"image[]", "a.png"}, {"image[]", "b.png"}, {"mask", "mask.png"}} {
		file, err := writer.CreateFormFile(part[0], part[1])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, part[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	for _, in := range [][2]string{
		{"application/json", `{"model":"edit-alias","images":[{"file_id":"file_image"}],"prompt":"edit"}`},
		{writer.FormDataContentType(), payload.String()},
	} {
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/edits", strings.NewReader(in[1]))
		c.Request.Header.Set("Content-Type", in[0])
		c.Set("api_key_id", key.ID)
		HandleOpenAIMedia(outbound.OutboundTypeOpenAIImageEdit, c)
		if response.Code != 200 || !strings.Contains(response.Body.String(), "edited") {
			t.Fatalf("image edit failed: %d %s", response.Code, response.Body)
		}
	}
}

func TestResponsesStreamsImageToolPreviewWithoutCapturingBodies(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	key := createRelayTestAPIKey(t, ctx)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" {
			t.Errorf("wrong response route: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, event := range []string{
			`{"type":"response.created","response":{"id":"resp_img","model":"response-upstream","status":"in_progress"}}`,
			`{"type":"response.image_generation_call.generating","item_id":"ig_test"}`,
			`{"type":"response.image_generation_call.partial_image","partial_image_b64":"private-preview","partial_image_index":0}`,
			`{"type":"response.completed","response":{"id":"resp_img","model":"response-upstream","status":"completed","output":[]}}`,
		} {
			_, _ = io.WriteString(w, "data: "+event+"\n\n")
		}
	}))
	defer upstream.Close()
	channel := createRelayTestChannel(t, ctx, "image responses", outbound.OutboundTypeOpenAIResponse, upstream.URL+"/v1")
	createOpenAIGrantGroup(t, ctx, channel, "image-responses", "response-upstream", outbound.OutboundTypeOpenAIResponse)
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"image-responses","input":"private-prompt","tools":[{"type":"image_generation","partial_images":2}],"stream":true}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("api_key_id", key.ID)
	Handler(inbound.InboundTypeOpenAIResponse, c)
	result := response.Body.String()
	preview := strings.Index(result, "private-preview")
	if response.Code != 200 || preview < 0 || strings.Index(result, "response.completed") < preview {
		t.Fatalf("missing or misordered preview, HTTP %d: %s", response.Code, result)
	}
	entry := lastRelayLog(t, ctx)
	requestLog, responseLog := readMediaLog(t, entry)
	if requestLog.Parameters["tool"] != "image_generation" || requestLog.Parameters["input"] != "private-prompt" || responseLog.PartialImages != 1 || strings.Contains(entry.ResponseContent, "private-preview") {
		t.Fatalf("unexpected Responses media summary: %+v", entry)
	}
}

func readMediaLog(t *testing.T, entry dbmodel.RelayLog) (mediaLogRequest, mediaLogResponse) {
	t.Helper()
	if !entry.MediaBodySummary || entry.RequestBodyRef != "" || entry.ResponseBodyRef != "" {
		t.Fatalf("expected summary with no original storage references: %+v", entry)
	}
	var request mediaLogRequest
	var response mediaLogResponse
	if err := json.Unmarshal([]byte(entry.RequestContent), &request); err != nil {
		t.Fatalf("decode request summary: %v", err)
	}
	if err := json.Unmarshal([]byte(entry.ResponseContent), &response); err != nil {
		t.Fatalf("decode response summary: %v", err)
	}
	return request, response
}
