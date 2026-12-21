package handlers

import (
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/relay"
	"github.com/bluelightgit/octopus/internal/server/middleware"
	"github.com/bluelightgit/octopus/internal/server/resp"
	"github.com/bluelightgit/octopus/internal/server/router"
	"github.com/bluelightgit/octopus/internal/task"
	"github.com/gin-gonic/gin"
	"strconv"
)

func init() {
	r := router.NewGroupRouter("/api/v1/operations").Use(middleware.Auth())
	r.AddRoute(router.NewRoute("/spend", "GET").Handle(getSpend))
	r.AddRoute(router.NewRoute("/spend", "POST").Use(middleware.RequireJSON()).Handle(func(c *gin.Context) {
		var policy *op.SpendPolicy
		if c.ShouldBindJSON(&policy) != nil || policy == nil || op.SetSpendPolicy(*policy) != nil {
			resp.Error(c, 400, "invalid spend policy")
			return
		}
		getSpend(c)
	}))
	r.AddRoute(router.NewRoute("/policy", "GET").Handle(func(c *gin.Context) { resp.Success(c, task.Status()) }))
	r.AddRoute(router.NewRoute("/policy", "POST").Use(middleware.RequireJSON()).Handle(func(c *gin.Context) {
		var p task.Policy
		if c.ShouldBindJSON(&p) != nil || task.SavePolicy(p) != nil {
			resp.Error(c, 400, "invalid policy")
			return
		}
		task.RunOperations()
		resp.Success(c, task.Status())
	}))
	r.AddRoute(router.NewRoute("/health", "GET").Handle(func(c *gin.Context) {
		rows, err := relay.Health(c.Request.Context())
		if err != nil {
			resp.Error(c, 500, "health unavailable")
			return
		}
		resp.Success(c, rows)
	}))
	r.AddRoute(router.NewRoute("/probe", "POST").Use(middleware.RequireJSON()).Handle(func(c *gin.Context) {
		var p relay.Probe
		if c.ShouldBindJSON(&p) != nil {
			resp.Error(c, 400, "invalid probe")
			return
		}
		result, err := relay.RunProbe(c.Request.Context(), p)
		if err != nil {
			resp.Error(c, 400, "route unavailable or unsupported")
			return
		}
		resp.Success(c, result)
	}))
	r.AddRoute(router.NewRoute("/analytics", "GET").Handle(func(c *gin.Context) {
		days, _ := strconv.Atoi(c.Query("days"))
		if days != 7 && days != 30 {
			days = 1
		}
		rows, err := op.Analyze(c.Request.Context(), days, c.Query("by"))
		if err != nil {
			resp.Error(c, 500, err.Error())
			return
		}
		resp.Success(c, rows)
	}))
	r.AddRoute(router.NewRoute("/active", "GET").Handle(func(c *gin.Context) { resp.Success(c, relay.RunningRequests()) }))
	r.AddRoute(router.NewRoute("/active/:id", "DELETE").Handle(func(c *gin.Context) {
		if !relay.CancelRequest(c.Param("id")) {
			resp.Error(c, 404, "request already ended")
			return
		}
		resp.Success(c, true)
	}))
}

func getSpend(c *gin.Context) {
	s, err := op.BudgetReport(c.Request.Context())
	if err != nil {
		resp.Error(c, 500, "spend report unavailable")
		return
	}
	// Only the selector label and ID belong in this response.
	channels, err := op.ChannelList(c.Request.Context())
	if err != nil {
		resp.Error(c, 500, "channels unavailable")
		return
	}
	names := make(map[int]string, len(channels))
	for _, ch := range channels {
		names[ch.ID] = ch.Name
	}
	resp.Success(c, struct {
		op.SpendReport
		Names map[int]string
	}{s, names})
}
