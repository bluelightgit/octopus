package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	dbmodel "github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/relay/balancer"
	"github.com/bluelightgit/octopus/internal/server/resp"
	"github.com/bluelightgit/octopus/internal/transformer/model"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
)

func responsesRequestUsesImageTool(body []byte) bool {
	type tool struct {
		Type string `json:"type"`
	}
	var request struct {
		Tools      []tool          `json:"tools"`
		ToolChoice json.RawMessage `json:"tool_choice"`
	}
	if len(body) == 0 || json.Unmarshal(body, &request) != nil {
		return false
	}
	if slices.ContainsFunc(request.Tools, func(t tool) bool { return t.Type == "image_generation" }) {
		return true
	}
	var choice tool
	return json.Unmarshal(request.ToolChoice, &choice) == nil && choice.Type == "image_generation"
}

func openAIRequestUsesMedia(req *model.InternalLLMRequest) bool {
	switch req.RawAPIFormat {
	case model.APIFormatOpenAIResponse:
		return responsesRequestUsesImageTool(req.ExtraBody)
	case model.APIFormatOpenAIChatCompletion:
		if req.Audio != nil || slices.Contains(req.Modalities, "audio") || messagesUseAudio(req.Messages) {
			return true
		}
		if req.RawOnly {
			var audioRequest struct {
				Audio      json.RawMessage `json:"audio"`
				Modalities []string        `json:"modalities"`
				Messages   []model.Message `json:"messages"`
			}
			_ = json.Unmarshal(req.RawRequest, &audioRequest)
			return len(audioRequest.Audio) > 0 && string(audioRequest.Audio) != "null" ||
				slices.Contains(audioRequest.Modalities, "audio") || messagesUseAudio(audioRequest.Messages)
		}
	}
	return false
}

func messagesUseAudio(messages []model.Message) bool {
	for _, message := range messages {
		if slices.ContainsFunc(message.Content.MultipleContent, func(part model.MessageContentPart) bool { return part.Type == "input_audio" }) {
			return true
		}
	}
	return false
}

func mediaGroup(c *gin.Context, modelName string, protocol outbound.OutboundType) (dbmodel.Group, bool) {
	if !modelAllowed(c, modelName) {
		resp.Error(c, http.StatusBadRequest, "model not supported")
		return dbmodel.Group{}, false
	}
	group, err := op.GroupGetEnabledMap(modelName, c.Request.Context())
	if err != nil {
		resp.Error(c, http.StatusNotFound, "model not found")
		return dbmodel.Group{}, false
	}
	items := make([]dbmodel.GroupItem, 0, len(group.Items))
	for _, item := range group.Items {
		if channel, _, err := groupItemChannel(c.Request.Context(), item); err == nil && channel.Type == protocol {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		resp.Error(c, http.StatusNotFound, "model has no route for this API")
		return dbmodel.Group{}, false
	}
	group.Items = items
	return group, true
}

func modelAllowed(c *gin.Context, name string) bool {
	models := c.GetString("supported_models")
	return models == "" || containsTrimmedString(strings.Split(models, ","), name)
}

func reserveMediaRequest(c *gin.Context) bool {
	status, message := mediaRequestQuotaError(c.Request.Context(), c.GetInt("api_key_id"), c.GetInt("media_daily_limit"), c.GetFloat64("api_key_max_cost"))
	if status != 0 {
		resp.Error(c, status, message)
	}
	return status == 0
}

func mediaRequestQuotaError(ctx context.Context, keyID, limit int, maxCost float64) (int, string) {
	if limit <= 0 && maxCost > 0 {
		return http.StatusForbidden, "set a daily media request limit on this key before using media APIs"
	}
	ok, err := op.ConsumeMediaRequest(ctx, keyID, limit)
	if err != nil {
		return http.StatusServiceUnavailable, "media quota unavailable"
	}
	if !ok {
		return http.StatusTooManyRequests, "daily media request limit reached"
	}
	return 0, ""
}

type mediaCandidate struct {
	channel *dbmodel.Channel
	key     dbmodel.ChannelKey
	baseURL string
}

func nextMediaCandidate(ctx context.Context, iter *balancer.Iterator, protocol outbound.OutboundType) (mediaCandidate, bool) {
	for iter.Next() {
		item := iter.Item()
		channel, keyID, err := groupItemChannel(ctx, item)
		if err != nil || !channel.Enabled {
			iter.Skip(item.ChannelID, keyID, "", "channel or grant unavailable")
			continue
		}
		if channel.Type != protocol {
			iter.Skip(channel.ID, keyID, channel.Name, "model protocol changed")
			continue
		}
		baseURL := channel.GetBaseUrl()
		key, ok := findPinnedChannelKey(channel, keyID)
		if baseURL == "" || !ok {
			iter.Skip(channel.ID, keyID, channel.Name, "address or grant key unavailable")
			continue
		}
		if iter.SkipCircuitBreak(channel.ID, key.ID, channel.Name) {
			continue
		}
		return mediaCandidate{channel: channel, key: key, baseURL: baseURL}, true
	}
	return mediaCandidate{}, false
}

func recordMediaAttempt(iter *balancer.Iterator, span *balancer.AttemptSpan, candidate mediaCandidate, status int, err error) {
	updateMediaKeyStatus(candidate, status)
	finishMediaAttempt(iter, span, candidate, status, err)
}

func updateMediaKeyStatus(candidate mediaCandidate, status int) {
	key := candidate.key
	key.StatusCode = status
	key.LastUseTimeStamp = time.Now().Unix()
	_ = op.ChannelKeyUpdate(key, 0)
}

func finishMediaAttempt(iter *balancer.Iterator, span *balancer.AttemptSpan, candidate mediaCandidate, status int, err error) {
	if err != nil {
		span.End(dbmodel.AttemptFailed, status, err.Error())
		balancer.RecordFailure(candidate.channel.ID, candidate.key.ID, iter.CircuitModel())
		return
	}
	span.End(dbmodel.AttemptSuccess, status, "")
	balancer.RecordSuccess(candidate.channel.ID, candidate.key.ID, iter.CircuitModel())
}

func mediaUpstreamStatusError(status int) error {
	return fmt.Errorf("upstream returned HTTP %d", status)
}
