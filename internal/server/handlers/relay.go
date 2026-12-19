package handlers

import (
	"net/http"

	"github.com/bluelightgit/octopus/internal/relay"
	"github.com/bluelightgit/octopus/internal/server/middleware"
	"github.com/bluelightgit/octopus/internal/server/router"
	"github.com/bluelightgit/octopus/internal/transformer/inbound"
	"github.com/gin-gonic/gin"
)

func init() {
	router.NewGroupRouter("/v1beta/models").Use(middleware.APIKeyAuth()).Use(middleware.RequireJSON()).AddRoute(router.NewRoute("/:operation", "POST").Handle(relay.HandleProviderOperation))
	router.NewGroupRouter("/v1/messages").Use(middleware.APIKeyAuth()).Use(middleware.RequireJSON()).AddRoute(router.NewRoute("/count_tokens", "POST").Handle(relay.HandleProviderOperation))
	ops := router.NewGroupRouter("/v1/responses").Use(middleware.APIKeyAuth())
	ops.AddRoute(router.NewRoute("/compact", "POST").Handle(relay.HandleResponseOperation))
	ops.AddRoute(router.NewRoute("/input_tokens", "POST").Handle(relay.HandleResponseOperation))
	ops.AddRoute(router.NewRoute("/:response_id", "GET").Handle(relay.HandleResponseOperation))
	ops.AddRoute(router.NewRoute("/:response_id", "DELETE").Handle(relay.HandleResponseOperation))
	ops.AddRoute(router.NewRoute("/:response_id/input_items", "GET").Handle(relay.HandleResponseOperation))
	ops.AddRoute(router.NewRoute("/:response_id/cancel", "POST").Handle(relay.HandleResponseOperation))

	router.NewGroupRouter("/v1").
		Use(middleware.APIKeyAuth()).
		Use(middleware.RequireJSON()).
		AddRoute(
			router.NewRoute("/chat/completions", http.MethodPost).
				Handle(chat),
		).
		AddRoute(
			router.NewRoute("/completions", http.MethodPost).
				Handle(completions),
		).
		AddRoute(
			router.NewRoute("/responses", http.MethodPost).
				Handle(response),
		).
		AddRoute(
			router.NewRoute("/responses", http.MethodGet).
				Handle(responseWebsocket),
		).
		AddRoute(
			router.NewRoute("/messages", http.MethodPost).
				Handle(message),
		).
		AddRoute(
			router.NewRoute("/embeddings", http.MethodPost).
				Handle(embedding),
		)
}

func chat(c *gin.Context) {
	relay.Handler(inbound.InboundTypeOpenAIChat, c)
}

func completions(c *gin.Context) {
	relay.Handler(inbound.InboundTypeOpenAICompletions, c)
}

func response(c *gin.Context) {
	relay.Handler(inbound.InboundTypeOpenAIResponse, c)
}

func responseWebsocket(c *gin.Context) {
	relay.HandleResponsesWebsocket(c)
}

func message(c *gin.Context) {
	relay.Handler(inbound.InboundTypeAnthropic, c)
}

func embedding(c *gin.Context) {
	relay.Handler(inbound.InboundTypeOpenAIEmbedding, c)
}
