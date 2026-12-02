package handlers

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bluelightgit/octopus/internal/body"
	"github.com/bluelightgit/octopus/internal/conf"
	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/objectstore"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/server/auth"
)

func setupS3TestStorage(t *testing.T, directory string) *objectstore.Store {
	t.Helper()
	endpoint, bucket := os.Getenv("OCTOPUS_TEST_S3_ENDPOINT"), os.Getenv("OCTOPUS_TEST_S3_BUCKET")
	if endpoint == "" || bucket == "" {
		t.Skip("requires OCTOPUS_TEST_S3_ENDPOINT and a disposable OCTOPUS_TEST_S3_BUCKET")
	}
	previous := conf.AppConfig.RelayBodyStorage
	conf.AppConfig.RelayBodyStorage = conf.RelayBodyStorage{
		Enabled: true, CaptureMedia: true, Backend: "s3", Directory: directory,
		S3: objectstore.Config{
			Endpoint: endpoint, Bucket: bucket, PathStyle: true, Prefix: objectstore.NewKey("octopus-integration/", ""),
		},
	}
	t.Cleanup(func() { conf.AppConfig.RelayBodyStorage = previous })
	if err := conf.AppConfig.RelayBodyStorage.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	store := conf.AppConfig.RelayBodyStorage.Objects()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		for _, prefix := range []string{objectstore.Staging, objectstore.Backups, objectstore.RelayBodies} {
			if _, err := store.Sweep(ctx, prefix, time.Now().Add(time.Hour), nil); err != nil {
				t.Errorf("clean up test objects under %s: %v", prefix, err)
			}
		}
	})
	return store
}

func disableTestTempFiles(t *testing.T) {
	t.Helper()
	missing := filepath.Join(t.TempDir(), "no-local-temp")
	t.Setenv("TMPDIR", missing)
	t.Setenv("TMP", missing)
	t.Setenv("TEMP", missing)
}

func assertNoS3Staging(t *testing.T, objects *objectstore.Store) {
	t.Helper()
	count, err := objects.Sweep(t.Context(), objectstore.Staging, time.Now().Add(time.Hour), nil)
	if err != nil || count != 0 {
		t.Fatalf("leftover staging objects: count=%d err=%v", count, err)
	}
}

func TestS3BackupAndHistoricalBodyMigration(t *testing.T) {
	ctx := t.Context()
	localDir := t.TempDir()
	store := setupS3TestStorage(t, localDir)
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "migration.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := op.InitCache(); err != nil {
		t.Fatal(err)
	}
	payload := make([]byte, 9<<20)
	_, _ = rand.Read(payload)
	capture := body.NewCapture(body.Config{Enabled: true, Directory: localDir, InlineMaxBytes: 16})
	if err := capture.Write(payload); err != nil {
		t.Fatal(err)
	}
	original, err := capture.Finish()
	if err != nil || original.Ref == "" {
		t.Fatalf("create historical local body: %+v err=%v", original, err)
	}
	const id = 9013
	row := model.RelayLog{ID: id, RequestBodyRef: original.Ref, RequestBodySize: original.Size, RequestBodySHA256: original.SHA256}
	if err := db.GetDB().Create(&row).Error; err != nil {
		t.Fatal(err)
	}

	disableTestTempFiles(t)
	for _, copied := range []int{1, 0} {
		result, err := op.MigrateRelayBodies(ctx)
		if err != nil || result.Verified != 1 || result.Copied != copied {
			t.Fatalf("migrate historical body: got %+v want copied=%d err=%v", result, copied, err)
		}
	}
	if _, err := os.Stat(filepath.Join(localDir, filepath.FromSlash(original.Ref))); err != nil {
		t.Fatalf("migration must preserve the local original: %v", err)
	}
	engine, err := registeredTestEngine()
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := auth.GenerateJWTToken(10)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, contentType string, input io.Reader) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, input)
		req.Header.Set("Authorization", "Bearer "+token)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, req)
		if response.Code != http.StatusOK {
			t.Fatalf("%s %s: HTTP %d %s", method, path, response.Code, response.Body.String())
		}
		return response
	}
	checkOriginal := func() {
		t.Helper()
		response := call(http.MethodGet, fmt.Sprintf("/api/v1/log/%d/body?kind=request", id), "", nil)
		if !bytes.Equal(response.Body.Bytes(), payload) ||
			response.Header().Get("X-Content-SHA256") != fmt.Sprintf("%x", sha256.Sum256(payload)) {
			t.Fatalf("full log body differs, size=%d", response.Body.Len())
		}
	}
	checkOriginal()

	saved := call(http.MethodPost, "/api/v1/setting/export/s3?include_logs=true", "", nil)
	var backup struct {
		Data struct {
			Key string `json:"key"`
		} `json:"data"`
	}
	if err := json.Unmarshal(saved.Body.Bytes(), &backup); err != nil || backup.Data.Key == "" {
		t.Fatalf("save S3 backup: %s, err=%v", saved.Body.String(), err)
	}
	download := call(http.MethodGet, "/api/v1/setting/export?include_logs=true&include_body_files=true", "", nil)

	removeRowAndObject := func() {
		t.Helper()
		if err := db.GetDB().Delete(&row).Error; err != nil {
			t.Fatal(err)
		}
		if err := store.Delete(ctx, objectstore.RelayBodies+original.Ref); err != nil {
			t.Fatal(err)
		}
	}
	removeRowAndObject()
	call(http.MethodPost, "/api/v1/setting/import?s3_key="+url.QueryEscape(backup.Data.Key), "", nil)
	checkOriginal()

	removeRowAndObject()
	var upload bytes.Buffer
	form := multipart.NewWriter(&upload)
	part, err := form.CreateFormFile("file", "archive.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := download.Body.WriteTo(part); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	call(http.MethodPost, "/api/v1/setting/import", form.FormDataContentType(), &upload)
	checkOriginal()
	assertNoS3Staging(t, store)
}

func TestS3ObjectLifecycle(t *testing.T) {
	ctx := t.Context()
	store := setupS3TestStorage(t, t.TempDir())
	key := objectstore.NewKey(objectstore.Staging, ".body")
	large := make([]byte, 9<<20)
	_, _ = rand.Read(large)
	if err := store.Put(ctx, key, "application/octet-stream", bytes.NewReader(large)); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, key, "application/octet-stream", strings.NewReader("overwrite")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("overwriting using PutObject returned %v", err)
	}
	other := bytes.Repeat([]byte{44}, len(large))
	if err := store.Put(ctx, key, "application/octet-stream", bytes.NewReader(other)); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("overwriting using CompleteMultipartUpload returned %v", err)
	}
	source, err := store.Open(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	download, err := io.ReadAll(source)
	_ = source.Close()
	if err != nil || !bytes.Equal(download, large) {
		t.Fatalf("the first object changed: bytes=%d err=%v", len(download), err)
	}

	aborted := objectstore.NewKey(objectstore.Staging, ".body")
	stream := store.StartUpload(ctx, aborted, "application/octet-stream")
	if _, err := stream.Write(large); err != nil {
		t.Fatal(err)
	}
	stream.Abort()
	if exists, err := store.Exists(ctx, aborted); err != nil || exists {
		t.Fatalf("aborted object visibility: exists=%t err=%v", exists, err)
	}

	extra := objectstore.NewKey(objectstore.Staging, ".body")
	if err := store.Put(ctx, extra, "application/octet-stream", strings.NewReader("temporary")); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteTemporary(ctx, key, extra); err != nil {
		t.Fatal(err)
	}
	assertNoS3Staging(t, store)
}
