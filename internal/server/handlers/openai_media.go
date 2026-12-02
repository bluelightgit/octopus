package handlers

import (
	"net/http"

	"github.com/bluelightgit/octopus/internal/relay"
	"github.com/bluelightgit/octopus/internal/server/middleware"
	"github.com/bluelightgit/octopus/internal/server/router"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
)

func init() {
	router.NewGroupRouter("/v1").
		Use(middleware.APIKeyAuth()).
		AddRoute(router.NewRoute("/images/generations", http.MethodPost).Handle(openAIMedia(outbound.OutboundTypeOpenAIImageGeneration))).
		AddRoute(router.NewRoute("/images/edits", http.MethodPost).Handle(openAIMedia(outbound.OutboundTypeOpenAIImageEdit))).
		AddRoute(router.NewRoute("/audio/transcriptions", http.MethodPost).Handle(openAIMedia(outbound.OutboundTypeOpenAITranscription))).
		AddRoute(router.NewRoute("/realtime", http.MethodGet).Handle(relay.HandleOpenAIRealtime))
}

func openAIMedia(protocol outbound.OutboundType) gin.HandlerFunc {
	return func(c *gin.Context) { relay.HandleOpenAIMedia(protocol, c) }
}
