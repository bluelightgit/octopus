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
	reply := traceText("assistant", "a distinct reply")
	later.rememberResponse(traceReply(reply))
	follow := traceChat(name, user, answer, traceText("user", "next"), reply, traceText("user", "now what?"))
	if follow.id != later.id {
		t.Fatal("a unique longer exchange should disambiguate a shared opening")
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

func TestConversationTraceToolResults(t *testing.T) {
	name := newTraceID()
	tool := func(id string) model.Message {
		result := traceText("tool", "result")
		result.ToolCallID = &id
		return result
	}
	first := traceChat(name, traceText("user", "query"))
	calls := model.Message{Role: "assistant", ToolCalls: []model.ToolCall{{ID: "a"}, {ID: "b"}}}
	first.rememberResponse(traceReply(calls))
	if next := traceChat(name, traceText("system", "new"), tool("b"), tool("a")); next.id != first.id {
		t.Fatal("parallel tool results should match across a rewritten prompt")
	}
	if traceChat(name, calls).id == first.id || traceChat(name, tool("other")).id == first.id {
		t.Fatal("unconfirmed tool calls must not match")
	}
	otherKey := newConversationTrace(55, 2, name, &model.InternalLLMRequest{
		RawAPIFormat: model.APIFormatOpenAIChatCompletion, Messages: []model.Message{tool("b")},
	})
	if otherKey.id == first.id {
		t.Fatal("tool result matched across API keys")
	}
	second := traceChat(name, traceText("user", "another query"))
	answer := traceText("assistant", "another answer")
	second.rememberResponse(traceReply(answer))
	second.rememberResponse(traceReply(model.Message{Role: "assistant", ToolCalls: []model.ToolCall{{ID: "c"}}}))
	for _, next := range []*conversationTrace{
		traceChat(name, tool("a"), tool("c")),
		traceChat(name, traceText("user", "another query"), answer, tool("a")),
	} {
		if next.id == first.id || next.id == second.id {
			t.Fatal("conflicting tool and history evidence must start a new session")
		}
	}
	second.rememberResponse(traceReply(calls))
	if next := traceChat(name, tool("b")); next.id == first.id || next.id == second.id {
		t.Fatal("a reused tool ID must not join two conversations")
	}
}

func TestConversationTraceRequiresTwoCompleteTurnsForTrimmedHistory(t *testing.T) {
	name := newTraceID()
	history := []model.Message{
		traceText("user", "q1"), traceText("assistant", "a1"),
		traceText("user", "q2"), traceText("assistant", "a2"),
	}
	record := func(origin string) string {
		input := []model.Message{traceText("system", origin), traceText("user", "initial"), traceText("assistant", origin)}
		input = append(input, history[:3]...)
		session := traceChat(name, input...)
		session.rememberResponse(traceReply(history[3]))
		return session.id
	}
	first := record("original")
	trimmed := append([]model.Message{traceText("system", "summary")}, history...)
	trimmed = append(trimmed, traceText("user", "q3"))
	if traceChat(name, trimmed...).id != first {
		t.Fatal("last two complete exchanges should survive a sliding window")
	}
	if traceChat(name, trimmed[3:]...).id == first {
		t.Fatal("one common exchange is not enough")
	}
	second := record("different")
	if got := traceChat(name, trimmed...).id; got == first || got == second {
		t.Fatal("ambiguous short history must not match")
	}
}
