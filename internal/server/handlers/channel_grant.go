package handlers

import (
	"net/http"
	"strconv"

	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/server/middleware"
	"github.com/bluelightgit/octopus/internal/server/resp"
	"github.com/bluelightgit/octopus/internal/server/router"
	"github.com/gin-gonic/gin"
)

func init() {
	router.NewGroupRouter("/api/v1/channel/grant").
		Use(middleware.Auth()).Use(middleware.RequireJSON()).
		AddRoute(router.NewRoute("/list", http.MethodGet).Handle(listChannelGrants)).
		AddRoute(router.NewRoute("/create", http.MethodPost).Handle(createChannelGrant)).
		AddRoute(router.NewRoute("/delete/:id", http.MethodDelete).Handle(deleteChannelGrant))
}

func listChannelGrants(c *gin.Context) {
	resp.Success(c, op.ChannelGrantList())
}

func createChannelGrant(c *gin.Context) {
	var grant model.ChannelGrant
	if err := c.ShouldBindJSON(&grant); err != nil {
		resp.Error(c, http.StatusBadRequest, "invalid channel grant")
		return
	}
	if err := op.ChannelGrantCreate(c.Request.Context(), &grant); err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	resp.Success(c, grant)
}

func deleteChannelGrant(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		resp.Error(c, http.StatusBadRequest, "invalid channel grant id")
		return
	}
	if err := op.ChannelGrantDelete(c.Request.Context(), id); err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	resp.Success(c, nil)
}
