package handlers

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/gin-gonic/gin"
)

func TestStreamLogFlushesBeforeAnyLogArrives(t *testing.T) {
	gin.SetMode(gin.TestMode)
	token, err := op.RelayLogStreamTokenCreate(func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { op.RelayLogStreamTokenRevoke(token) })

	router := gin.New()
	router.GET("/api/v1/log/stream", streamLog)
	server := httptest.NewServer(router)
	defer server.Close()

	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get(server.URL + "/api/v1/log/stream?token=" + token)
	if err != nil {
		t.Fatalf("connect to idle log stream: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("unexpected stream status or content type: %d %q", response.StatusCode, response.Header.Get("Content-Type"))
	}
	reader := bufio.NewReader(response.Body)
	comment, err := reader.ReadString('\n')
	if err != nil || comment != ": connected\n" {
		t.Fatalf("initial SSE comment = %q, err = %v", comment, err)
	}
	separator, err := reader.ReadString('\n')
	if err != nil || separator != "\n" {
		t.Fatalf("SSE comment separator = %q, err = %v", separator, err)
	}
}

func TestLogFiltersListAndStream(t *testing.T) {
	gin.SetMode(gin.TestMode)
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "log-filters.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := op.InitCache(); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := op.RelayLogClear(ctx); err != nil {
		t.Fatal(err)
	}
	match := model.RelayLog{ID: 1, SessionTraceID: "session-test", ClientIP: "2001:db8::1", ChannelId: 7}
	legacy := model.RelayLog{ID: 2, ChannelId: 7}
	otherChannel := model.RelayLog{ID: 3, SessionTraceID: match.SessionTraceID, ClientIP: match.ClientIP, ChannelId: 8}
	otherClient := model.RelayLog{ID: 4, SessionTraceID: match.SessionTraceID, ClientIP: "198.51.100.80", ChannelId: 7}
	otherSession := model.RelayLog{ID: 5, SessionTraceID: "different-session", ClientIP: match.ClientIP, ChannelId: 7}
	if err := db.GetDB().Create(&[]model.RelayLog{match, legacy, otherChannel, otherClient, otherSession}).Error; err != nil {
		t.Fatal(err)
	}
	if err := op.RelayLogAdd(ctx, match); err != nil {
		t.Fatal(err)
	}

	engine := gin.New()
	engine.GET("/api/v1/log/list", listLog)
	engine.GET("/api/v1/log/stream", streamLog)
	list := func(query string) []model.RelayLog {
		t.Helper()
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/log/list?"+query, nil))
		var result struct{ Data []model.RelayLog }
		if err := json.Unmarshal(response.Body.Bytes(), &result); response.Code != http.StatusOK || err != nil {
			t.Fatalf("list logs: HTTP %d, %v, %s", response.Code, err, response.Body)
		}
		return result.Data
	}
	const filters = "session_trace_id=session-test&client_ip=2001%3A0DB8%3A%3A1&channel_id=7"
	firstPage := list(filters + "&page_size=1")
	if len(firstPage) != 1 || firstPage[0].ID <= otherSession.ID || firstPage[0].ClientIP != match.ClientIP {
		t.Fatalf("expected matching buffered row, got %+v", firstPage)
	}
	if err := op.RelayLogAdd(ctx, match); err != nil {
		t.Fatal(err)
	}
	older := list(filters + "&before_id=" + strconv.FormatInt(firstPage[0].ID, 10))
	if len(older) != 1 || older[0].ID != match.ID {
		t.Fatalf("expected matching older row despite new arrivals, got %+v", older)
	}
	byChannel := list("channel_id=7")
	if len(byChannel) != 6 || byChannel[4].ID != legacy.ID {
		t.Fatalf("expected channel filter to include pre-upgrade rows, got %+v", byChannel)
	}

	server := httptest.NewServer(engine)
	defer server.Close()
	token, err := op.RelayLogStreamTokenCreate(func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	defer op.RelayLogStreamTokenRevoke(token)
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get(server.URL + "/api/v1/log/stream?token=" + token + "&" + filters)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	if header, err := reader.ReadString('\n'); response.StatusCode != http.StatusOK || err != nil || header != ": connected\n" {
		t.Fatalf("stream did not connect: status=%d header=%q err=%v", response.StatusCode, header, err)
	}
	if _, err := reader.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	for _, log := range []model.RelayLog{otherChannel, otherClient, otherSession, match} {
		if err := op.RelayLogAdd(ctx, log); err != nil {
			t.Fatal(err)
		}
	}
	line, err := reader.ReadString('\n')
	var log model.RelayLog
	if err != nil || json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &log) != nil ||
		log.SessionTraceID != match.SessionTraceID || log.ClientIP != match.ClientIP || log.ChannelId != match.ChannelId {
		t.Fatalf("unexpected filtered stream event: %s, %v", line, err)
	}
}
