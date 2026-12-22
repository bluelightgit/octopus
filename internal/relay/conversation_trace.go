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
	prefix   traceDigest
	hasInput bool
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

func (d traceDigest) key() string {
	return "chat:" + hex.EncodeToString(d[:])
}

func newTraceID() string { return strings.ToLower(rand.Text()) }

func newConversationTrace(apiKeyID, groupID int, requestModel string, req *model.InternalLLMRequest) *conversationTrace {
	if req == nil {
		return nil
	}
	switch req.RawAPIFormat {
	case model.APIFormatOpenAIChatCompletion, model.APIFormatAnthropicMessage, model.APIFormatOpenAICompletions:
	default:
		return nil
	}
	t := &conversationTrace{apiKeyID: apiKeyID}
	if req.RawOnly || len(req.Messages) == 0 {
		t.id = newTraceID()
		return t
	}
	t.prefix = sha256.Sum256([]byte(fmt.Sprintf("%d/%s/%s", groupID, req.RawAPIFormat, requestModel)))
	var hints []string
	for _, message := range req.Messages {
		m := traceMessage(message)
		t.append(m)
		if t.hasInput && m.Role == "assistant" && isSubstantiveConversationMessage(m) {
			hints = append(hints, t.prefix.key())
		}
	}
	t.id, _ = sessionTraces.resolve(apiKeyID, hints)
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
	if (m.Role == "user" || m.Role == "tool") && isSubstantiveConversationMessage(m) {
		t.hasInput = true
	}
	data, _ := json.Marshal(m) // canonical messages contain only strings, structs and slices
	t.prefix = t.prefix.extend(data)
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
		sessionTraces.remember(t.apiKeyID, completed.prefix.key(), t.id)
	}
}
