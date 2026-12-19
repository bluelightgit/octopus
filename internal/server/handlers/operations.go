package handlers

import (
	"github.com/bluelightgit/octopus/internal/relay"
	"github.com/bluelightgit/octopus/internal/server/middleware"
	"github.com/bluelightgit/octopus/internal/server/resp"
	"github.com/bluelightgit/octopus/internal/server/router"
	"github.com/gin-gonic/gin"
)

func init() {
	r := router.NewGroupRouter("/api/v1/operations").Use(middleware.Auth())
	r.AddRoute(router.NewRoute("/active", "GET").Handle(func(c *gin.Context) { resp.Success(c, relay.RunningRequests()) }))
	r.AddRoute(router.NewRoute("/active/:id", "DELETE").Handle(func(c *gin.Context) {
		if !relay.CancelRequest(c.Param("id")) {
			resp.Error(c, 404, "request already ended")
			return
		}
		resp.Success(c, true)
	}))
}
