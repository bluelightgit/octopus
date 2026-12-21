package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/server/auth"
)

func TestAdminSessionLifecycle(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("OCTOPUS_INITIAL_ADMIN_PASSWORD", "")
	os.Unsetenv("OCTOPUS_INITIAL_ADMIN_PASSWORD")
	if e := db.InitDB("sqlite", filepath.Join(t.TempDir(), "session.db"), false); e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e := op.UserInit(); e != nil {
		t.Fatal(e)
	}
	defer auth.RevokeAll()
	const f = "data/initial-admin-password"
	b, e := os.ReadFile(f)
	if e != nil || len(b) < 20 {
		t.Fatal("missing private bootstrap file")
	}
	password := strings.TrimSpace(string(b))
	t.Setenv("OCTOPUS_INITIAL_ADMIN_PASSWORD", "invalid")
	if e = op.UserInit(); e != nil {
		t.Fatal("existing account changed", e)
	}
	g, e := registeredTestEngine()
	if e != nil {
		t.Fatal(e)
	}
	if e = g.SetTrustedProxies(nil); e != nil {
		t.Fatal(e)
	}
	call := func(path, token string, data any, want int) model.UserLoginResponse {
		t.Helper()
		payload, _ := json.Marshal(data)
		method := http.MethodPost
		if path == "status" {
			method = http.MethodGet
		}
		req := httptest.NewRequest(method, "/api/v1/user/"+path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "192.0.2.15:2451"
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		g.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: HTTP %d, expected %d", path, w.Code, want)
		}
		var response struct{ Data model.UserLoginResponse }
		if path == "login" && want == 200 {
			if e = json.Unmarshal(w.Body.Bytes(), &response); e != nil || response.Data.Token == "" {
				t.Fatal("missing token")
			}
		}
		return response.Data
	}
	sign := func(seconds int) string {
		t.Helper()
		response := call("login", "", model.UserLogin{Username: "admin", Password: password, Expire: seconds}, 200)
		expiry, e := time.Parse(time.RFC3339, response.ExpireAt)
		if e != nil || time.Until(expiry) > 24*time.Hour || time.Until(expiry) < 24*time.Hour-5*time.Second {
			t.Fatal("wrong expiry")
		}
		call("status", response.Token, nil, 200)
		return response.Token
	}
	a, bearer := sign(86400), sign(2000000000)
	call("login", "", model.UserLogin{Username: "admin", Password: password, Expire: -2}, 400)
	call("logout", a, nil, 200)
	call("status", a, nil, 401)
	call("status", bearer, nil, 200)
	ticket, e := op.RelayLogStreamTokenCreate(func() bool { return auth.VerifyJWTToken(bearer) })
	if e != nil {
		t.Fatal(e)
	}
	valid := op.RelayLogStreamTokenTake(ticket)
	if valid == nil || !valid() || op.RelayLogStreamTokenTake(ticket) != nil {
		t.Fatal("stream ticket must be single-use")
	}
	c := sign(86400)
	call("logout-all", c, nil, 200)
	call("status", bearer, nil, 401)
	call("status", c, nil, 401)
	if valid() {
		t.Fatal("stream still authorized")
	}
	token := sign(86400)
	call("change-password", token, model.UserChangePassword{OldPassword: password, NewPassword: "short"}, 400)
	call("status", token, nil, 200)
	call("change-password", token, model.UserChangePassword{OldPassword: password, NewPassword: "longer-temp-password"}, 200)
	if _, e = os.Stat(f); !os.IsNotExist(e) {
		t.Fatal("bootstrap file not retired")
	}
	call("status", token, nil, 401)
	password = "longer-temp-password"
	sign(86400)
}

func TestAdminThrottleWindow(t *testing.T) {
	now := time.Now()
	ip := "192.0.2.100"
	for i := 0; i < 5; i++ {
		finish, wait := beginLogin(ip, now)
		if wait != 0 {
			t.Fatal(i, wait)
		}
		finish(false)
	}
	if _, wait := beginLogin(ip, now); wait == 0 {
		t.Fatal("burst admitted")
	}
	for _, client := range []string{"192.0.2.101", ip} {
		finish, wait := beginLogin(client, now.Add(5*time.Minute))
		if wait != 0 {
			t.Fatal("window reset")
		}
		finish(true)
	}
}
