package relay

import (
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/transformer/inbound"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResponseOperationsIsolationAndCursor(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	key := createRelayTestAPIKey(t, ctx)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer upstream-key" {
			t.Error("wrong route")
		}
		if strings.HasSuffix(r.URL.Path, "/compact") || strings.HasSuffix(r.URL.Path, "/input_tokens") {
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), "origin") {
				t.Error("model not mapped")
			}
		}
		if r.URL.Query().Get("stream") == "true" {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: "+r.URL.Query().Get("starting_after")+"\n\n")
			return
		}
		io.WriteString(w, r.URL.Path)
	}))
	defer srv.Close()
	ch := createRelayTestChannel(t, ctx, "op", outbound.OutboundTypeOpenAIResponse, srv.URL+"/v1")
	createRelayTestGroupItem(t, ctx, "alias", ch.ID, "origin")
	group, _ := op.GroupGetEnabledMap("alias", ctx)
	m := NewRelayMetrics(key.ID, "alias", nil)
	m.bindResponse(group.ID, affinityRoute{ChannelID: ch.ID, ChannelKeyID: ch.Keys[0].ID, BaseURL: ch.GetBaseUrl()}, "origin", "resp_1")
	engine := gin.New()
	owner := key.ID
	engine.Use(func(c *gin.Context) { c.Set("api_key_id", owner) })
	for _, r := range []struct{ method, path string }{{"GET", "/:response_id"}, {"POST", "/compact"}, {"POST", "/input_tokens"}, {"POST", "/:response_id/cancel"}, {"GET", "/:response_id/input_items"}, {"DELETE", "/:response_id"}} {
		engine.Handle(r.method, "/v1/responses"+r.path, HandleResponseOperation)
	}
	call := func(method, path string, code int, expect string) {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(method, "/v1/responses"+path, strings.NewReader(`{"model":"alias","input":"hi"}`)))
		if w.Code != code || !strings.Contains(w.Body.String(), expect) {
			t.Fatalf("operation %s: %d %s", path, w.Code, w.Body.String())
		}
	}
	owner++
	call("GET", "/resp_1", 404, "")
	owner--
	call("GET", "/resp_1?stream=true&starting_after=42", 200, "data: 42")
	call("POST", "/compact", 200, "/compact")
	call("POST", "/input_tokens", 200, "/input_tokens")
	call("GET", "/resp_1/input_items", 200, "/resp_1/input_items")
	call("POST", "/resp_1/cancel", 200, "/resp_1/cancel")
	call("DELETE", "/resp_1", 200, "/resp_1")
	call("GET", "/resp_1", 404, "")

}

func TestConcurrentBackgroundUsageClaim(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	k := createRelayTestAPIKey(t, ctx)
	if err := op.LLMCreate(model.LLMInfo{Name: "priced-test", LLMPrice: model.LLMPrice{Input: 5, CacheRead: 2, Output: 10}}, ctx); err != nil {
		t.Fatal(err)
	}
	events := make(chan float64, 6)
	var jobs []*RelayMetrics
	for i := 0; i < 6; i++ {
		m := NewRelayMetrics(k.ID, "alias", nil)
		m.ActualModel = "priced-test"
		m.bindResponse(1, affinityRoute{ChannelID: 1, ChannelKeyID: 1}, "priced-test", "resp_same")
		m.readResponsesUsage([]byte(`{"response":{"usage":{"input_tokens":100,"output_tokens":25,"input_tokens_details":{"cached_tokens":50}}}}`))
		jobs = append(jobs, m)
	}
	for _, m := range jobs {
		go func() { m.reserveUsage(); events <- m.Stats.TotalCost() }()
	}
	var cost float64
	for range jobs {
		cost += <-events
	}
	if math.Abs(cost-.0006) > .00000001 {
		t.Fatalf("duplicate or missing costs %.9f", cost)
	}
}

func TestQueuedPostThenResumeAndPollOnce(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	k := createRelayTestAPIKey(t, ctx)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" {
			io.WriteString(w, `{"object":"response","id":"resp_bg","status":"queued","model":"origin","output":[],"usage":null}`)
			return
		}
		if r.URL.Path != "/v1/responses/resp_bg" {
			t.Error("wrong response path")
		}
		end := `{"id":"resp_bg","status":"completed","usage":{"input_tokens":21,"output_tokens":6,"total_tokens":27}}`
		if r.URL.Query().Get("stream") == "true" {
			if r.URL.Query().Get("starting_after") != "13" {
				t.Error("cursor missing")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, `id: 14`+"\n"+`data: {"type":"response.completed","sequence_number":14,"response":`+end+`}`+"\n\n")
			return
		}
		io.WriteString(w, end)
	}))
	defer srv.Close()
	ch := createRelayTestChannel(t, ctx, "background", outbound.OutboundTypeOpenAIResponse, srv.URL+"/v1")
	createRelayTestGroupItem(t, ctx, "async", ch.ID, "origin")
	g := gin.New()
	g.Use(func(c *gin.Context) { c.Set("api_key_id", k.ID) })
	g.POST("/v1/responses", func(c *gin.Context) { Handler(inbound.InboundTypeOpenAIResponse, c) })
	g.GET("/v1/responses/:response_id", HandleResponseOperation)
	for _, a := range []struct{ path, verb, expect string }{{"", "POST", "queued"}, {"/resp_bg?stream=true&starting_after=13", "GET", "id: 14"}, {"/resp_bg", "GET", "completed"}, {"/resp_bg", "GET", "completed"}} {
		w := httptest.NewRecorder()
		g.ServeHTTP(w, httptest.NewRequest(a.verb, "/v1/responses"+a.path, strings.NewReader(`{"model":"async","input":"hi","background":true,"stream":false}`)))
		if w.Code != 200 || !strings.Contains(w.Body.String(), a.expect) {
			t.Fatal(a, w.Code, w.Body.String())
		}
		report, err := op.BudgetReport(ctx)
		if err != nil || (report.Global.Pending > 0) != (a.verb == "POST") {
			t.Fatalf("reservation after %s: %v, %v", a.verb, report.Global, err)
		}
		if a.verb == "POST" {
			if err := op.SetSpendPolicy(op.SpendPolicy{Enforce: true, Global: op.BudgetCap{Daily: report.Global.Pending}}); err != nil {
				t.Fatal(err)
			}
			if hold, err := op.ReserveSpend(ctx, k.ID, ch.ID, .01, true); err == nil {
				hold.Release()
				t.Fatal("queued reservation did not block a new generation")
			}
		}
	}
	if st := op.StatsAPIKeyGet(k.ID); st.InputToken != 21 || st.OutputToken != 6 {
		t.Fatal(st)
	}
}
