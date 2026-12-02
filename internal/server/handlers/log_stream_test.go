package handlers

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bluelightgit/octopus/internal/op"
	"github.com/gin-gonic/gin"
)

func TestStreamLogFlushesBeforeAnyLogArrives(t *testing.T) {
	gin.SetMode(gin.TestMode)
	token, err := op.RelayLogStreamTokenCreate()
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
