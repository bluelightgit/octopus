package relay

import (
	"bytes"
	"encoding/json"
	"fmt"
)

type mediaUsage struct {
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	TotalTokens  int64   `json:"total_tokens"`
	Seconds      float64 `json:"seconds"`
}

func (usage *mediaUsage) add(delta mediaUsage) {
	usage.InputTokens += delta.InputTokens
	usage.OutputTokens += delta.OutputTokens
	usage.TotalTokens += delta.TotalTokens
	usage.Seconds += delta.Seconds
}

func (usage mediaUsage) record(metrics *RelayMetrics) {
	if usage == (mediaUsage{}) {
		metrics.RecordExecutionTrace("media_usage: unavailable")
		return
	}
	metrics.mediaResponse.Usage = &usage
	metrics.Stats.InputToken = usage.InputTokens
	metrics.Stats.OutputToken = usage.OutputTokens
	metrics.RecordExecutionTrace(fmt.Sprintf("media_usage: input_tokens=%d output_tokens=%d total_tokens=%d seconds=%.3f", usage.InputTokens, usage.OutputTokens, usage.TotalTokens, usage.Seconds))
}

type mediaUsageTail []byte

func (tail *mediaUsageTail) Write(chunk []byte) (int, error) {
	const limit = 16 << 10
	size := len(chunk)
	if size >= limit {
		*tail = append((*tail)[:0], chunk[size-limit:]...)
		return size, nil
	}
	if excess := len(*tail) + size - limit; excess > 0 {
		remaining := copy(*tail, (*tail)[excess:])
		*tail = (*tail)[:remaining]
	}
	*tail = append(*tail, chunk...)
	return size, nil
}

func (tail mediaUsageTail) usage() mediaUsage {
	// Native image responses may contain a large base64 value before usage.
	// Keep a small suffix and decode only the final usage object.
	key := []byte(`"usage"`)
	index := bytes.LastIndex(tail, key)
	if index < 0 {
		return mediaUsage{}
	}
	field := bytes.TrimSpace(tail[index+len(key):])
	if len(field) == 0 || field[0] != ':' {
		return mediaUsage{}
	}
	var usage mediaUsage
	if err := json.NewDecoder(bytes.NewReader(field[1:])).Decode(&usage); err != nil {
		return mediaUsage{}
	}
	return usage
}
