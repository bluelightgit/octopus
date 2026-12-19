package relay

import (
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthManualProbe(t *testing.T) {
	ctx := setupRelayTestEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "HEAD" {
			return
		}
		if r.Header.Get("Authorization") != "Bearer upstream-key" {
			t.Error("bad credential")
		}
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), `"stream":true`) {
			io.WriteString(w, `data: {"type":"response.completed","response":{"error":null}}`+"\n\n")
			return
		}
		io.WriteString(w, "{\"output\":[]}")
	}))
	defer srv.Close()
	ch := createRelayTestChannel(t, ctx, "provider", outbound.OutboundTypeOpenAIResponse, srv.URL)
	createRelayTestGroupItem(t, ctx, "probe", ch.ID, "small")
	rows, err := Health(ctx)
	if err != nil || len(rows) != 1 || rows[0].State != "ready" {
		t.Fatal(rows, err)
	}
	p := Probe{Group: "probe", Mode: "HTTP", Member: rows[0].Member, KeyID: rows[0].KeyID}
	res, err := RunProbe(ctx, p)
	if err != nil || !res.OK {
		t.Fatal(res, err)
	}
	p.Mode = "SSE"
	if res, err := RunProbe(ctx, p); err != nil || !res.OK {
		t.Fatal(res, err)
	}
	p.Endpoint = 32
	if _, err := RunProbe(ctx, p); err == nil {
		t.Fatal("invalid endpoint accepted")
	}
}
