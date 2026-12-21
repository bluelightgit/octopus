package handlers

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/server/auth"
	"github.com/bluelightgit/octopus/internal/server/middleware"
	"github.com/bluelightgit/octopus/internal/server/resp"
	"github.com/bluelightgit/octopus/internal/server/router"
	"github.com/gin-gonic/gin"
)

func init() {
	router.NewGroupRouter("/api/v1/user").
		Use(middleware.RequireJSON()).
		AddRoute(
			router.NewRoute("/login", http.MethodPost).
				Handle(login),
		)
	router.NewGroupRouter("/api/v1/user").
		Use(middleware.Auth()).
		Use(middleware.RequireJSON()).
		AddRoute(
			router.NewRoute("/change-password", http.MethodPost).
				Handle(changePassword),
		).
		AddRoute(
			router.NewRoute("/change-username", http.MethodPost).
				Handle(changeUsername),
		).
		AddRoute(
			router.NewRoute("/logout", http.MethodPost).Handle(func(c *gin.Context) {
				auth.Revoke(strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer "))
				resp.Success(c, "ok")
			}),
		).AddRoute(
		router.NewRoute("/logout-all", http.MethodPost).Handle(func(c *gin.Context) {
			auth.RevokeAll()
			resp.Success(c, "ok")
		}),
	).AddRoute(
		router.NewRoute("/status", http.MethodGet).
			Handle(status),
	)
}

// Limit bcrypt work even when requests arrive simultaneously. A successful
// login clears earlier failures, a full table is swept before refusing new IPs.
type loginWindow struct {
	start    time.Time
	attempts int
}

var loginGate = struct {
	sync.Mutex
	byIP  map[string]loginWindow
	slots chan struct{}
}{byIP: map[string]loginWindow{}, slots: make(chan struct{}, 8)}

func beginLogin(ip string, now time.Time) (func(bool), int) {
	loginGate.Lock()
	defer loginGate.Unlock()
	const window = 5 * time.Minute
	if len(loginGate.byIP) >= 4096 {
		for k, v := range loginGate.byIP {
			if now.Sub(v.start) >= window {
				delete(loginGate.byIP, k)
			}
		}
	}
	w, exists := loginGate.byIP[ip]
	if !exists && len(loginGate.byIP) >= 4096 {
		return nil, 60
	}
	if !exists || now.Sub(w.start) >= window {
		w = loginWindow{start: now}
	}
	if w.attempts >= 5 {
		return nil, 1 + int((window-now.Sub(w.start))/time.Second)
	}
	select {
	case loginGate.slots <- struct{}{}:
	default:
		return nil, 1
	}
	w.attempts++
	loginGate.byIP[ip] = w
	return func(success bool) {
		<-loginGate.slots
		if success {
			loginGate.Lock()
			delete(loginGate.byIP, ip)
			loginGate.Unlock()
		}
	}, 0
}

func login(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	var user model.UserLogin
	if err := c.ShouldBindJSON(&user); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	if user.Expire < -1 {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidParam)
		return
	}
	done, wait := beginLogin(c.ClientIP(), time.Now())
	if done == nil {
		c.Header("Retry-After", strconv.Itoa(wait))
		resp.Error(c, http.StatusTooManyRequests, "Too many login attempts")
		return
	}
	token, expire, err := auth.Login(user.Username, user.Password, user.Expire)
	done(err == nil)
	if err != nil {
		resp.Error(c, http.StatusUnauthorized, resp.ErrUnauthorized)
		return
	}
	c.Header("Cache-Control", "no-store")
	resp.Success(c, model.UserLoginResponse{Token: token, ExpireAt: expire})
}

func changePassword(c *gin.Context) {
	var user model.UserChangePassword
	if err := c.ShouldBindJSON(&user); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	if err := op.UserChangePassword(user.OldPassword, user.NewPassword); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidParam)
		return
	}
	auth.RevokeAll()
	resp.Success(c, "password changed successfully")
}

func changeUsername(c *gin.Context) {
	var user model.UserChangeUsername
	if err := c.ShouldBindJSON(&user); err != nil {
		resp.Error(c, http.StatusBadRequest, resp.ErrInvalidJSON)
		return
	}
	if err := op.UserChangeUsername(user.NewUsername); err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	auth.RevokeAll()
	resp.Success(c, "username changed successfully")
}

func status(c *gin.Context) {
	resp.Success(c, "ok")
}
