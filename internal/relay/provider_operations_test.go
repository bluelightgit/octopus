package relay

import (
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNativeProviderOperations(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	key := createRelayTestAPIKey(t, ctx)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("key") || r.Header.Get("Authorization") != "" {
			t.Error("forwarded caller credentials")
		}
		if r.URL.Path == "/v1/messages/count_tokens" {
			data, _ := io.ReadAll(r.Body)
			if r.Header.Get("x-api-key") != "upstream-key" || !strings.Contains(string(data), "claude-native") {
				t.Error("incorrect Anthropic route")
			}
			io.WriteString(w, `{"input_tokens":8}`)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/v1beta/models/gemini-native:") || r.Header.Get("x-goog-api-key") != "upstream-key" {
			t.Error("incorrect Gemini route")
		}
		if strings.HasSuffix(r.URL.Path, "countTokens") {
			io.WriteString(w, `{"totalTokens":5}`)
			return
		}
		msg := `{"candidates":[{"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":6,"cachedContentTokenCount":2,"candidatesTokenCount":3,"thoughtsTokenCount":1,"totalTokenCount":10}}`
		if r.URL.Query().Get("alt") == "sse" {
			w.Header().Set("Content-Type", "text/event-stream")
			msg = "data: " + msg + "\n\n"
		}
		io.WriteString(w, msg)
	}))
	defer srv.Close()
	for _, a := range []struct {
		n, path string
		p       outbound.OutboundType
	}{{"gemini", "/v1beta", outbound.OutboundTypeGemini}, {"claude", "/v1", outbound.OutboundTypeAnthropic}} {
		ch := createRelayTestChannel(t, ctx, a.n, a.p, srv.URL+a.path)
		createRelayTestGroupItem(t, ctx, a.n, ch.ID, a.n+"-native")
	}
	engine := gin.New()
	engine.Use(func(c *gin.Context) { c.Set("api_key_id", key.ID); c.Set("supported_models", "claude,gemini") })
	engine.POST("/v1/messages/count_tokens", HandleProviderOperation)
	engine.POST("/v1beta/models/:operation", HandleProviderOperation)
	for _, a := range []struct {
		path, expect string
		status       int
	}{{"/v1/messages/count_tokens", "input_tokens", 200}, {"/v1beta/models/gemini:countTokens?key=local", "totalTokens", 200}, {"/v1beta/models/gemini:generateContent", "usageMetadata", 200}, {"/v1beta/models/gemini:streamGenerateContent?alt=sse", "data: ", 200}, {"/v1beta/models/claude:generateContent", "native", 503}, {"/v1beta/models/other:countTokens", "unavailable", 403}, {"/v1beta/models/gemini:other", "unknown", 404}} {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest("POST", a.path, strings.NewReader(`{"model":"claude","contents":[]}`)))
		if w.Code != a.status || !strings.Contains(w.Body.String(), a.expect) {
			t.Fatal(a.path, w.Code, w.Body.String())
		}
	}
	if st := op.StatsAPIKeyGet(key.ID); st.InputToken != 12 || st.OutputToken != 8 {
		t.Fatal(st)
	}
}
