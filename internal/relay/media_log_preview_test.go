package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bluelightgit/octopus/internal/transformer/inbound"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
)

func TestMediaJSONPreviewPreservesMetadataAroundLargeImageData(t *testing.T) {
	encoded := strings.Repeat("large-image-data", 70000)
	body := `{"usage":{"input_tokens":3,"output_tokens":9},"data":[{"b64_json":"` + encoded + `"},{"url":"https://example.com/private?sig=secret"}],"output_format":"webp"}`
	var preview mediaJSONPreview
	for start := 0; start < len(body); start += 233 {
		preview.write([]byte(body[start:min(start+233, len(body))]))
	}
	if len(preview.result()) > 1024 || strings.Contains(string(preview.result()), encoded[:40]) {
		t.Fatal("large image data was retained in the preview")
	}
	var r mediaLogResponse
	r.observeJSON(preview.result())
	if r.ImageCount != 2 || r.OutputFormat != "webp" || strings.Join(r.ImageEncodings, ",") != "base64,url" || r.Usage == nil || r.Usage.OutputTokens != 9 {
		t.Fatalf("missing image metadata: %+v", r)
	}
}

func TestMediaSSEPreviewCombinesFragmentedTranscriptEvents(t *testing.T) {
	body := "event: transcript.text.delta\r\ndata: {\"type\":\"transcript.text.delta\",\r\ndata: \"delta\":\"quote \\\"and text\"}\r\n\r\n" +
		"data: {\"type\":\"transcript.text.delta\",\"delta\":\" more\"}\n\n"
	var response mediaLogResponse
	preview := mediaSSEPreview{onEvent: response.observeJSON}
	for _, char := range []byte(body) {
		preview.write([]byte{char})
	}
	preview.finish()
	if response.Transcript != `quote "and text more` {
		t.Fatalf("transcript was not reconstructed: %q", response.Transcript)
	}
}

func TestEmbeddingRelayLogsKeepOrdinaryJSONBodies(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	key := createRelayTestAPIKey(t, ctx)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"object":"list","model":"embedding-upstream","data":[{"object":"embedding","index":0,"embedding":[0.1,0.2]}],"usage":{"prompt_tokens":2,"total_tokens":2}}`)
	}))
	defer upstream.Close()
	channel := createRelayTestChannel(t, ctx, "embedding", outbound.OutboundTypeOpenAIEmbedding, upstream.URL+"/v1")
	createRelayTestGroupItem(t, ctx, "embed-alias", channel.ID, "embedding-upstream")
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(`{"model":"embed-alias","input":"normal embedding input"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("api_key_id", key.ID)
	Handler(inbound.InboundTypeOpenAIEmbedding, c)
	if response.Code != http.StatusOK {
		t.Fatalf("embedding relay returned %d: %s", response.Code, response.Body)
	}
	entry := lastRelayLog(t, ctx)
	if entry.MediaBodySummary || !strings.Contains(entry.RequestContent, "normal embedding input") || !strings.Contains(entry.ResponseContent, `[0.1,0.2]`) {
		t.Fatalf("embedding log lost its ordinary JSON bodies: %+v", entry)
	}
}
