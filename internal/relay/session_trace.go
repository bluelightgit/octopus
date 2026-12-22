package relay

import (
	"container/list"
	"sync"
	"time"
)

const (
	maxSessionTraceKeys = 8192
	sessionTraceTTL     = 24 * time.Hour
)

type sessionTraceKey struct {
	apiKeyID int
	hint     string
}

type sessionTraceEntry struct {
	key     sessionTraceKey
	traceID string
	seenAt  time.Time
}

// Trace hints stay local to the process, like the routing affinity caches.
// Only the resulting trace ID is written to the log.
type sessionTraceCache struct {
	mu      sync.Mutex
	entries map[sessionTraceKey]*list.Element
	use     list.List
}

var sessionTraces = sessionTraceCache{entries: make(map[sessionTraceKey]*list.Element)}

// resolve reports whether any hint was known. A known but ambiguous result
// must not fall back to weaker evidence (e.g. the same last two turns).
func (c *sessionTraceCache) resolve(apiKeyID int, hints []string) (string, bool) {
	if len(hints) == 0 {
		return "", false
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	var match string
	for _, hint := range hints {
		key := sessionTraceKey{apiKeyID: apiKeyID, hint: hint}
		element := c.entries[key]
		if element == nil {
			continue
		}
		entry := element.Value.(sessionTraceEntry)
		if now.Sub(entry.seenAt) > sessionTraceTTL {
			c.use.Remove(element)
			delete(c.entries, key)
			continue
		}
		if entry.traceID == "" || match != "" && match != entry.traceID {
			return "", true
		}
		match = entry.traceID
		c.use.MoveToFront(element)
	}
	return match, match != ""
}

func (c *sessionTraceCache) remember(apiKeyID int, hint, traceID string) {
	key := sessionTraceKey{apiKeyID: apiKeyID, hint: hint}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if element := c.entries[key]; element != nil {
		previous := element.Value.(sessionTraceEntry)
		if now.Sub(previous.seenAt) <= sessionTraceTTL && previous.traceID != traceID {
			// A hint shared by independent requests is ambiguous until it expires.
			traceID = ""
		}
		element.Value = sessionTraceEntry{key: key, traceID: traceID, seenAt: now}
		c.use.MoveToFront(element)
		return
	}
	c.entries[key] = c.use.PushFront(sessionTraceEntry{key: key, traceID: traceID, seenAt: now})
	if len(c.entries) > maxSessionTraceKeys {
		oldest := c.use.Back()
		delete(c.entries, oldest.Value.(sessionTraceEntry).key)
		c.use.Remove(oldest)
	}
}
