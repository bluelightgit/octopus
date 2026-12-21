package relay

import (
	"context"
	"encoding/json"
	"math"

	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/price"
)

// Conservative text estimate, not a tokenizer. Use the actual route's pricing,
// the serialized input size and the requested output ceiling (4096 if omitted).
// Previous server-side context, tools and provider-side adjustments may differ.
func (m *RelayMetrics) reserveSpend(ctx context.Context, channel int, model string, body []byte) error {
	m.hold.Release()
	m.hold = nil
	priceInfo := price.GetLLMPrice(model)
	priced := !m.skipBodyCapture.Load() && priceInfo != nil && (priceInfo.Input > 0 || priceInfo.Output > 0)
	var estimate float64
	if priced {
		var limits struct {
			Output           int64 `json:"max_output_tokens"`
			Tokens           int64 `json:"max_tokens"`
			Completion       int64 `json:"max_completion_tokens"`
			N                int64
			GenerationConfig struct{ MaxOutputTokens int64 }
		}
		if req := m.InternalRequest; req != nil {
			if len(body) == 0 {
				body = req.RawRequest
			}
			if req.MaxCompletionTokens != nil {
				limits.Completion = *req.MaxCompletionTokens
			}
			if req.MaxTokens != nil {
				limits.Tokens = *req.MaxTokens
			}
		}
		if len(body) > 0 {
			_ = json.Unmarshal(body, &limits)
		}
		output := max(limits.Tokens, limits.Output, limits.Completion, limits.GenerationConfig.MaxOutputTokens)
		if output <= 0 {
			output = 4096
		}
		in := max(priceInfo.Input, priceInfo.CacheWrite, priceInfo.CacheRead)
		estimate = (float64(len(body))*in + float64(output)*float64(max(1, limits.N))*priceInfo.Output) * 1e-6
		if math.IsInf(estimate, 0) || math.IsNaN(estimate) || estimate < 0 {
			estimate = 0
			priced = false
		}
	}
	var err error
	m.hold, err = op.ReserveSpend(ctx, m.APIKeyID, channel, estimate, priced)
	return err
}

func (m *RelayMetrics) settleSpend(channel, tokens int, cost float64) error {
	if m.bound && m.ResponseID != "" {
		digest := hashAffinityString(m.ResponseID)
		if m.settled {
			return m.hold.SettleResponse(m.APIKeyID, channel, tokens, cost, digest)
		}
		if m.InternalRequest != nil && m.hold != nil {
			var req struct{ Background bool }
			if json.Unmarshal(m.InternalRequest.RawRequest, &req) == nil && req.Background && cost == 0 && tokens == 0 {
				return m.hold.Park(digest)
			}
		}
	}
	return m.hold.Settle(m.APIKeyID, channel, tokens, cost)
}
