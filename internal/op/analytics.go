package op

import (
	"context"
	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"sort"
	"time"
)

type Breakdown struct {
	CacheReadCost, CacheWriteCost                      float64
	CacheWriteTokens                                   int64
	Name                                               string
	Calls, Failures, Retries, Unknown, Media, Unpriced int
	Input, Output, Cached, Reasoning                   int64
	Cost                                               float64
	FirstMs, P95                                       int
	samples                                            []int
}

func (b *Breakdown) add(row model.RelayLog) {
	b.Calls++
	if row.MediaBodySummary {
		b.Media++
	}
	if row.Unpriced {
		b.Unpriced++
	}
	if row.Error != "" || row.Outcome != "" && row.Outcome != "completed" {
		b.Failures++
	}
	if !row.UsageKnown && row.InputTokens == 0 && row.OutputTokens == 0 {
		b.Unknown++
	}
	b.Retries += max(0, row.TotalAttempts-1)
	b.Input += int64(row.InputTokens)
	b.Output += int64(row.OutputTokens)
	b.Cached += row.CachedTokens
	b.CacheReadCost += row.CacheReadCost
	b.CacheWriteCost += row.CacheWriteCost
	b.CacheWriteTokens += row.CacheWriteTokens
	b.Reasoning += row.ReasoningTokens
	b.Cost += row.Cost
	if row.Ftut > 0 {
		b.FirstMs += row.Ftut
		b.samples = append(b.samples, row.Ftut)
	}
}

// Analyze recent logs without fetching archived content, prompts or responses.
func Analyze(ctx context.Context, days int, group string) ([]*Breakdown, error) {
	return AnalyzeSince(ctx, time.Now().Add(-time.Duration(days)*24*time.Hour).Unix(), group)
}
func AnalyzeSince(ctx context.Context, start int64, group string) ([]*Breakdown, error) {
	const limit = 10000
	rows := make([]model.RelayLog, 0)
	relayLogFlushLock.RLock()
	defer relayLogFlushLock.RUnlock()
	relayLogCacheLock.Lock()
	for i := len(relayLogCache) - 1; i >= 0 && len(rows) < limit; i-- {
		if relayLogCache[i].Time >= start {
			rows = append(rows, relayLogCache[i])
		}
	}
	relayLogCacheLock.Unlock()
	if enabled, _ := SettingGetBool(model.SettingKeyRelayLogKeepEnabled); enabled && len(rows) < limit {
		var more []model.RelayLog
		err := db.GetReadDB().WithContext(ctx).Select("cache_read_cost", "cache_write_cost", "cache_write_tokens", "unpriced", "media_body_summary", "actual_model_name", "request_model_name", "channel_name", "request_api_key_name", "protocol", "outcome", "usage_known", "input_tokens", "output_tokens", "cached_tokens", "reasoning_tokens", "session_trace_id", "ftut", "cost", "total_attempts", "error").Where("time>=?", start).Order("id DESC").Limit(limit - len(rows)).Find(&more).Error
		if err != nil {
			return nil, err
		}
		rows = append(rows, more...)
	}
	by := map[string]*Breakdown{}
	for _, r := range rows {
		name := r.ActualModelName
		switch group {
		case "group":
			name = r.RequestModelName
		case "channel":
			name = r.ChannelName
		case "protocol":
			name = r.Protocol
		case "key":
			name = r.RequestAPIKeyName
		case "session":
			name = r.SessionTraceID
		}
		if name == "" {
			name = "—"
		}
		if by[name] == nil {
			by[name] = &Breakdown{Name: name}
		}
		by[name].add(r)
	}
	out := make([]*Breakdown, 0, len(by))
	for _, b := range by {
		if n := len(b.samples); n > 0 {
			sort.Ints(b.samples)
			b.FirstMs /= n
			b.P95 = b.samples[(n*95-1)/100]
		}
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Cost == out[j].Cost {
			return out[i].Name < out[j].Name
		}
		return out[i].Cost > out[j].Cost
	})
	return out, nil
}
