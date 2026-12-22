package relay

import (
	"fmt"

	dbmodel "github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/transformer/model"
)

// Parse the native hints once. Only the route builder can add the strict
// fallback key, which must never merge independent generations in the logs.
func buildResponsesContexts(group dbmodel.Group, apiKeyID int, name string, req *model.InternalLLMRequest) (*responsesStatefulRequestContext, string) {
	if req == nil || req.RawAPIFormat != model.APIFormatOpenAIResponse {
		return nil, ""
	}
	state := parseResponsesRequestState(req.RawRequest)
	keys := state.lookupKeys(group.ID, name)
	traceID := state.traceID(apiKeyID, group.ID, name, keys)
	return responsesRoute(group, apiKeyID, name, keys), traceID
}

func (s responsesRequestState) traceID(apiKeyID, groupID int, name string, keys []string) string {
	hints := make([]string, 0, len(keys))
	for _, key := range keys {
		hints = append(hints, hashAffinityString(key))
	}
	if id, known := sessionTraces.resolve(apiKeyID, hints); known {
		if id == "" {
			return newTraceID()
		}
		return id
	}
	// A client thread can correlate a full-input retry without pinning a route.
	var key string
	switch {
	case s.ConversationID != "":
		key = responsesAffinityKeyForConversation(groupID, name, s.ConversationID)
	case s.ClientThreadID != "":
		key = fmt.Sprintf("group=%d|model=%s|client-thread=%s", groupID, name, s.ClientThreadID)
	default:
		return "" // HTTP can still match a replayed history.
	}
	return hashAffinityString(responsesAffinityStoreKey(apiKeyID, key))[:32]
}

// A WebSocket can carry unrelated generations. Its connection ID is already
// logged separately, so only native continuation signals link their sessions.
func websocketTraceID(id string) string {
	if id != "" {
		return id
	}
	return newTraceID()
}

// Share payload parsing only. Routing stays optional and tracing is per turn,
// even when multiple response.create frames share one WebSocket.
type responsesObserver struct {
	route   *responsesStatefulRequestContext
	metrics *RelayMetrics
}

func (o responsesObserver) ObserveLookupKey(key string) {
	o.route.ObserveLookupKey(key)
	o.metrics.rememberResponseTrace(key)
}

func (m *RelayMetrics) rememberResponseTrace(key string) {
	if m != nil && m.SessionTraceID != "" {
		sessionTraces.remember(m.APIKeyID, hashAffinityString(key), m.SessionTraceID)
	}
}
