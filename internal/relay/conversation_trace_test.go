package relay

import (
	"container/list"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/bluelightgit/octopus/internal/transformer/model"
)

func traceText(role, text string) model.Message {
	return model.Message{Role: role, Content: model.MessageContent{Content: &text}}
}

func traceChat(name string, messages ...model.Message) *conversationTrace {
	return newConversationTrace(1, 2, name, &model.InternalLLMRequest{
		RawAPIFormat: model.APIFormatOpenAIChatCompletion,
		Messages:     messages,
	})
}

func traceReply(m model.Message) *model.InternalLLMResponse {
	return &model.InternalLLMResponse{Choices: []model.Choice{{Message: &m}}}
}

func TestConversationTraceIsolation(t *testing.T) {
	name := newTraceID()
	user := traceText("user", "hello")
	answer := traceText("assistant", "hi")
	original := traceChat(name, user)
	original.rememberResponse(nil)
	if traceChat(name, user, answer).id == original.id {
		t.Fatal("an unanswered request must not bind a client-provided answer")
	}
	withReasoning := answer
	withReasoning.ReasoningContent = strPtr("hidden")
	original.rememberResponse(traceReply(withReasoning))
	req := &model.InternalLLMRequest{RawAPIFormat: model.APIFormatOpenAIChatCompletion,
		Messages: []model.Message{user, answer, traceText("user", "again")}}
	if newConversationTrace(1, 2, name, req).id != original.id {
		t.Fatal("visible history should match even when hidden reasoning was dropped")
	}
	for _, other := range []*conversationTrace{
		newConversationTrace(9, 2, name, req),
		newConversationTrace(1, 9, name, req),
		newConversationTrace(1, 2, name+"-other", req),
		newConversationTrace(1, 2, name, &model.InternalLLMRequest{RawAPIFormat: model.APIFormatAnthropicMessage, Messages: req.Messages}),
		newConversationTrace(1, 2, name, &model.InternalLLMRequest{RawAPIFormat: req.RawAPIFormat, RawOnly: true}),
	} {
		if other == nil || other.id == "" || other.id == original.id {
			t.Fatal("expected a fresh ID for a different scope or opaque request")
		}
	}
	if newConversationTrace(1, 2, name, &model.InternalLLMRequest{RawAPIFormat: model.APIFormatOpenAIEmbedding}) != nil {
		t.Fatal("embeddings should not create chat sessions")
	}
}

func TestConversationTraceConcurrentIdenticalExchanges(t *testing.T) {
	name := newTraceID()
	user, answer := traceText("user", "hello"), traceText("assistant", "hi")
	var wg sync.WaitGroup
	ids := make([]string, 12)
	for i := range ids {
		wg.Go(func() {
			trace := traceChat(name, user)
			ids[i] = trace.id
			trace.rememberResponse(traceReply(answer))
		})
	}
	wg.Wait()
	later := traceChat(name, user, answer, traceText("user", "next"))
	seen := map[string]bool{later.id: true}
	for _, id := range ids {
		if id == "" || seen[id] {
			t.Fatal("independent initial prompts or ambiguous history shared an ID")
		}
		seen[id] = true
	}
}

func TestSessionTraceExpiryAndCapacity(t *testing.T) {
	c := sessionTraceCache{entries: make(map[sessionTraceKey]*list.Element)}
	c.remember(1, "old", "id")
	e := c.use.Front()
	entry := e.Value.(sessionTraceEntry)
	entry.seenAt = time.Now().Add(-24*time.Hour - time.Second)
	e.Value = entry
	if _, ok := c.resolve(1, []string{"old"}); ok {
		t.Fatal("expired trace still matched")
	}
	for i := 0; i <= maxSessionTraceKeys; i++ {
		c.remember(1, fmt.Sprint(i), "id")
	}
	if _, ok := c.resolve(1, []string{"0"}); ok || c.use.Len() != maxSessionTraceKeys || len(c.entries) != maxSessionTraceKeys {
		t.Fatal("oldest trace was not evicted")
	}
}
