package handlers

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/bluelightgit/octopus/internal/conf"
	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/objectstore"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/server/auth"
	"github.com/bluelightgit/octopus/internal/server/router"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
)

var registeredTestEngine = sync.OnceValues(func() (*gin.Engine, error) {
	engine := gin.New()
	return engine, router.RegisterAll(engine)
})

func TestOpenAIMediaRoutesAuthenticateAndForwardMultipart(t *testing.T) {
	testOpenAIMediaRoutes(t, false)
}

func TestS3OpenAIMediaRoutes(t *testing.T) {
	testOpenAIMediaRoutes(t, true)
}

func testOpenAIMediaRoutes(t *testing.T, useS3 bool) {
	gin.SetMode(gin.TestMode)
	previousStorage := conf.AppConfig.RelayBodyStorage
	conf.AppConfig.RelayBodyStorage = conf.RelayBodyStorage{Enabled: true, CaptureMedia: true, Directory: t.TempDir()}
	t.Cleanup(func() { conf.AppConfig.RelayBodyStorage = previousStorage })
	var objects *objectstore.Store
	if useS3 {
		objects = setupS3TestStorage(t, conf.AppConfig.RelayBodyStorage.Directory)
	}
	ctx := context.Background()
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "test.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := op.InitCache(); err != nil {
		t.Fatal(err)
	}
	apiKey := model.APIKey{
		Name: "test-audio", APIKey: "sk-" + conf.APP_NAME + "-test-audio", Enabled: true, MaxCost: 2, SupportedModels: "audio-alias",
	}
	if err := op.APIKeyCreate(&apiKey, ctx); err != nil {
		t.Fatal(err)
	}
	audio := bytes.Repeat([]byte{0, 1, 2, 3, 4}, 230000)
	if useS3 {
		audio = make([]byte, 9<<20)
		_, _ = rand.Read(audio)
		disableTestTempFiles(t)
	}
	var upstreamCalls atomic.Int32
	const upstreamResult = `{"text":"hello transcription","usage":{"type":"duration","seconds":2.5}}`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		if r.URL.Path != "/v1/audio/transcriptions" || r.Header.Get("Authorization") != "Bearer provider-audio" || r.Header.Get("X-API-Key") != "" {
			t.Error("incorrect upstream transcription routing or authentication")
		}
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			t.Errorf("upstream multipart: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer r.MultipartForm.RemoveAll()
		if r.FormValue("model") != "upstream-transcribe" || strings.Join(r.MultipartForm.Value["include[]"], ",") != "a,b" {
			t.Errorf("upstream form values: %v", r.MultipartForm.Value)
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("missing upstream file: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil || header.Filename != "test.wav" || !bytes.Equal(data, audio) {
			t.Errorf("upstream file mismatch: %q size=%d error=%v", header.Filename, len(data), err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, upstreamResult)
	}))
	defer upstream.Close()
	channel := model.Channel{
		Name: "test-audio-provider", Enabled: true, BaseUrls: []model.BaseUrl{{URL: upstream.URL}},
		Keys: []model.ChannelKey{{Enabled: true, ChannelKey: "provider-audio"}},
	}
	if err := op.ChannelCreate(&channel, ctx); err != nil {
		t.Fatal(err)
	}
	grant := model.ChannelGrant{
		ChannelID: channel.ID, ChannelKeyID: channel.Keys[0].ID, ModelName: "upstream-transcribe", OutboundType: outbound.OutboundTypeOpenAITranscription,
	}
	if err := op.ChannelGrantCreate(ctx, &grant); err != nil {
		t.Fatal(err)
	}
	if err := op.GroupCreate(&model.Group{Name: "audio-alias", Items: []model.GroupItem{{ChannelGrantID: grant.ID}}}, ctx); err != nil {
		t.Fatal(err)
	}

	var payload bytes.Buffer
	form := multipart.NewWriter(&payload)
	for _, field := range [][2]string{{"include[]", "a"}, {"include[]", "b"}} {
		if err := form.WriteField(field[0], field[1]); err != nil {
			t.Fatal(err)
		}
	}
	part, err := form.CreateFormFile("file", "test.wav")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(audio); err != nil {
		t.Fatal(err)
	}
	if err := form.WriteField("model", "audio-alias"); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	payload.WriteString("original multipart epilogue\r\n")
	engine, err := registeredTestEngine()
	if err != nil {
		t.Fatal(err)
	}
	realtime := httptest.NewRecorder()
	realtimeRequest := httptest.NewRequest(http.MethodGet, "/v1/realtime", nil)
	realtimeRequest.Header.Set("Authorization", "Bearer "+apiKey.APIKey)
	engine.ServeHTTP(realtime, realtimeRequest)
	if realtime.Code != http.StatusUpgradeRequired {
		t.Fatalf("expected Realtime route to require a WebSocket upgrade, got %d", realtime.Code)
	}
	call := func(path, bearer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(payload.Bytes()))
		req.Header.Set("Content-Type", form.FormDataContentType())
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		result := httptest.NewRecorder()
		engine.ServeHTTP(result, req)
		return result
	}
	if response := call("/v1/audio/transcriptions", ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated request: %d", response.Code)
	}
	if response := call("/v1/audio/transcriptions", apiKey.APIKey); response.Code != http.StatusForbidden {
		t.Fatalf("cost-limited key without media quota: %d", response.Code)
	}
	limit := 1
	apiKey.MediaDailyLimit = &limit
	if err := op.APIKeyUpdate(&apiKey, ctx); err != nil {
		t.Fatal(err)
	}
	if response := call("/v1/images/edits", apiKey.APIKey); response.Code != http.StatusNotFound {
		t.Fatalf("used a transcription grant for image edits: %d", response.Code)
	}
	if response := call("/v1/audio/transcriptions", apiKey.APIKey); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "hello transcription") {
		t.Fatalf("transcription failed: %d %s", response.Code, response.Body)
	}
	if response := call("/v1/audio/transcriptions", apiKey.APIKey); response.Code != http.StatusTooManyRequests || upstreamCalls.Load() != 1 {
		t.Fatalf("quota status=%d, provider calls=%d", response.Code, upstreamCalls.Load())
	}
	entries, err := op.RelayLogList(ctx, nil, nil, 1, 5)
	if err != nil || len(entries) == 0 {
		t.Fatalf("missing transcription relay entry: %v", err)
	}
	entry := entries[0]
	if !entry.MediaBodySummary || !strings.Contains(entry.RequestContent, `"file_count":1`) || strings.Contains(entry.RequestContent, "test.wav") || !strings.Contains(entry.ResponseContent, `"transcript_preview":"hello transcription"`) || !strings.Contains(entry.ResponseContent, `"seconds":2.5`) {
		t.Fatalf("unexpected transcription log: %+v", entry)
	}
	if entry.RequestBodyRef == "" || entry.ResponseBodyRef == "" {
		t.Fatal("transcription originals were not archived")
	}
	token, _, err := auth.GenerateJWTToken(10)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		kind, contentType string
		body              []byte
	}{
		{"request", form.FormDataContentType(), payload.Bytes()},
		{"response", "application/json", []byte(upstreamResult)},
	} {
		url := fmt.Sprintf("/api/v1/log/%d/body?kind=%s", entry.ID, want.kind)
		req := httptest.NewRequest(http.MethodGet, url, nil)
		unauthed := httptest.NewRecorder()
		engine.ServeHTTP(unauthed, req)
		if unauthed.Code == http.StatusOK {
			t.Fatalf("unauthenticated %s download succeeded", want.kind)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		download := httptest.NewRecorder()
		engine.ServeHTTP(download, req)
		if download.Code != http.StatusOK || !bytes.Equal(download.Body.Bytes(), want.body) || download.Header().Get("X-Original-Content-Type") != want.contentType {
			t.Fatalf("%s archive mismatch: HTTP %d bytes=%d want=%d type=%q", want.kind, download.Code, download.Body.Len(), len(want.body), download.Header().Get("X-Original-Content-Type"))
		}
	}
	if useS3 {
		assertNoS3Staging(t, objects)
		files, err := os.ReadDir(conf.AppConfig.RelayBodyStorage.Directory)
		if err != nil || len(files) != 0 {
			t.Fatalf("unexpected local body files: %v, err=%v", files, err)
		}
	}
}
