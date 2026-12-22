package relay

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/bluelightgit/octopus/internal/transformer/model"
)

// A log trace belongs to the incoming request, across every channel attempt.
// It has no routing state and never supplies keys to a route or sticky cache.
type conversationTrace struct {
	apiKeyID int
	id       string
	scope    traceDigest
	prefix   traceDigest
	hasInput bool
	// Track two consecutive user turns without retaining any message bodies.
	previous, current traceDigest
	answered          bool
}

type traceDigest [sha256.Size]byte

// Hash each message once. Re-encoding all preceding messages at each assistant
// boundary would make tracing a long agent history quadratic.
func (d traceDigest) extend(data []byte) traceDigest {
	h := sha256.New()
	h.Write(d[:])
	h.Write(data)
	h.Sum(d[:0])
	return d
}

func (d traceDigest) key(kind string) string {
	return kind + ":" + hex.EncodeToString(d[:])
}

func (t *conversationTrace) toolKey(id string) string {
	return t.scope.extend([]byte(id)).key("tool")
}

func (t *conversationTrace) recentKey() string {
	if !t.answered || t.previous == (traceDigest{}) {
		return ""
	}
	return t.previous.extend(t.current[:]).key("recent")
}

func newTraceID() string { return strings.ToLower(rand.Text()) }

func newConversationTrace(apiKeyID, groupID int, requestModel string, req *model.InternalLLMRequest) *conversationTrace {
	if req == nil {
		return nil
	}
	switch req.RawAPIFormat {
	case model.APIFormatOpenAIChatCompletion, model.APIFormatAnthropicMessage, model.APIFormatOpenAICompletions, model.APIFormatOpenAIResponse:
	default:
		return nil
	}
	t := &conversationTrace{apiKeyID: apiKeyID}
	if req.RawOnly || len(req.Messages) == 0 {
		t.id = newTraceID()
		return t
	}
	t.scope = sha256.Sum256([]byte(fmt.Sprintf("%d/%s/%s", groupID, req.RawAPIFormat, requestModel)))
	t.prefix = t.scope
	var tools, prefixes []string
	var recent string
	for _, message := range req.Messages {
		m := traceMessage(message)
		t.append(m)
		// A client-provided assistant tool call is not evidence by itself.
		// Only a result referencing a previously observed tool ID qualifies.
		if m.Role == "tool" && m.ToolCallID != "" {
			tools = append(tools, t.toolKey(m.ToolCallID))
		}
		if t.hasInput && m.Role == "assistant" && isSubstantiveConversationMessage(m) {
			prefixes = append(prefixes, t.prefix.key("prefix"))
			recent = t.recentKey()
		}
	}
	// Tool results and exact history must agree. Try the last two complete
	// turns only if neither strong signal was known (e.g. a sliding window).
	var known bool
	t.id, known = sessionTraces.resolve(apiKeyID, tools, prefixes...)
	if !known && recent != "" {
		t.id, _ = sessionTraces.resolve(apiKeyID, []string{recent})
	}
	if t.id == "" {
		t.id = newTraceID()
	}
	return t
}

// Clients normally replay the visible reply without provider-specific reasoning
// or caching annotations. Keep this normalization local to log matching.
func traceMessage(message model.Message) canonicalConversationMessage {
	m := canonicalizeConversationMessage(message)
	m.Reasoning, m.ReasoningSignature, m.CacheControl = "", "", nil
	for i := range m.Content {
		m.Content[i].CacheControl = nil
	}
	for i := range m.ToolCalls {
		m.ToolCalls[i].CacheControl = nil
	}
	if len(m.Content) == 1 && m.Content[0].Type == "text" && m.Content[0].Text == "" {
		m.Content = nil
	}
	return m
}

func (t *conversationTrace) append(m canonicalConversationMessage) {
	substantive := isSubstantiveConversationMessage(m)
	if (m.Role == "user" || m.Role == "tool") && substantive {
		t.hasInput = true
	}
	data, _ := json.Marshal(m) // canonical messages contain only strings, structs and slices
	digest := sha256.Sum256(data)
	t.prefix = t.prefix.extend(digest[:])
	if m.Role == "user" {
		t.previous = traceDigest{}
		if t.answered {
			t.previous = t.current
		}
		t.answered = false
		t.current = traceDigest{}
		if substantive {
			t.current = t.scope
		}
	}
	if t.current != (traceDigest{}) {
		t.current = t.current.extend(digest[:])
		t.answered = m.Role == "assistant" && substantive && len(m.ToolCalls) == 0
	}
}

func (t *conversationTrace) rememberResponse(response *model.InternalLLMResponse) {
	if t == nil || !t.hasInput || response == nil {
		return
	}
	for _, choice := range response.Choices {
		if choice.Message == nil {
			continue
		}
		m := traceMessage(*choice.Message)
		if m.Role == "" {
			m.Role = "assistant"
		}
		if m.Role != "assistant" || !isSubstantiveConversationMessage(m) {
			continue
		}
		// Only index an exchange we actually completed, never the prompt alone
		// or a purported assistant reply supplied by the client.
		completed := *t
		completed.append(m)
		sessionTraces.remember(t.apiKeyID, completed.prefix.key("prefix"), t.id)
		for _, call := range m.ToolCalls {
			if call.ID != "" {
				sessionTraces.remember(t.apiKeyID, t.toolKey(call.ID), t.id)
			}
		}
		if recent := completed.recentKey(); recent != "" {
			sessionTraces.remember(t.apiKeyID, recent, t.id)
		}
	}
}
