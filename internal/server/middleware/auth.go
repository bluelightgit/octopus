package middleware

import (
	"net/http"
	"strings"
	"time"

	"github.com/bluelightgit/octopus/internal/conf"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/server/auth"
	"github.com/bluelightgit/octopus/internal/server/resp"
	"github.com/gin-gonic/gin"
)

func Auth() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := c.GetHeader("Authorization")
		if token == "" {
			resp.Error(c, http.StatusBadRequest, resp.ErrBadRequest)
			c.Abort()
			return
		}
		if !auth.VerifyJWTToken(strings.TrimPrefix(token, "Bearer ")) {
			resp.Error(c, http.StatusUnauthorized, resp.ErrUnauthorized)
			c.Abort()
			return
		}
		c.Next()
	}
}

func APIKeyAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		var apiKey string

		if k := c.GetHeader("x-goog-api-key"); strings.HasPrefix(c.Request.URL.Path, "/v1beta/models/") && k != "" {
			apiKey = k
		} else if key := c.Request.Header.Get("x-api-key"); key != "" {
			apiKey = key
		} else if authorization := c.Request.Header.Get("Authorization"); authorization != "" {
			apiKey = strings.TrimPrefix(authorization, "Bearer ")
		}

		if apiKey == "" {
			resp.Error(c, http.StatusUnauthorized, resp.ErrUnauthorized)
			c.Abort()
			return
		}

		if !strings.HasPrefix(apiKey, "sk-"+conf.APP_NAME+"-") {
			resp.Error(c, http.StatusUnauthorized, resp.ErrUnauthorized)
			c.Abort()
			return
		}
		apiKeyObj, err := op.APIKeyGetByAPIKey(apiKey, c.Request.Context())
		if err != nil {
			resp.Error(c, http.StatusUnauthorized, resp.ErrUnauthorized)
			c.Abort()
			return
		}
		if !apiKeyObj.Enabled {
			resp.Error(c, http.StatusUnauthorized, "API key is disabled")
			c.Abort()
			return
		}
		if apiKeyObj.ExpireAt > 0 && apiKeyObj.ExpireAt < time.Now().Unix() {
			resp.Error(c, http.StatusUnauthorized, "API key has expired")
			c.Abort()
			return
		}
		statsAPIKey := op.StatsAPIKeyGet(apiKeyObj.ID)
		path := c.Request.URL.Path
		socket := path == "/v1/responses" && c.Request.Method == "GET" || path == "/v1/realtime"
		generation := (strings.HasPrefix(path, "/v1/") || strings.HasPrefix(path, "/v1beta/models/")) && c.Request.Method == "POST" && !strings.HasSuffix(path, "/cancel")
		if generation || socket {
			if p, err := op.CurrentSpendPolicy(); err != nil || p.Paused {
				resp.Error(c, http.StatusTooManyRequests, "new generations paused")
				c.Abort()
				return
			}
		}
		if (generation || socket) && apiKeyObj.MaxCost > 0 && apiKeyObj.MaxCost <= statsAPIKey.TotalCost() {
			resp.Error(c, http.StatusUnauthorized, "API key has reached the max cost")
			c.Abort()
			return
		}
		if generation || socket {
			release, err := op.AdmitKey(c.Request.Context(), apiKeyObj, socket)
			if err != nil {
				resp.Error(c, 429, err.Error())
				c.Abort()
				return
			}
			defer release()
		}
		c.Set("supported_models", apiKeyObj.SupportedModels)
		c.Set("api_key_id", apiKeyObj.ID)
		if apiKeyObj.MediaDailyLimit != nil {
			c.Set("media_daily_limit", *apiKeyObj.MediaDailyLimit)
		}
		c.Set("api_key_max_cost", apiKeyObj.MaxCost)
		c.Next()
	}
}
