package model

import (
	"strings"
	"time"

	transformerModel "github.com/bluelightgit/octopus/internal/transformer/model"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
)

type AutoGroupType int

const (
	AutoGroupTypeNone  AutoGroupType = 0 //不自动分组
	AutoGroupTypeFuzzy AutoGroupType = 1 //模糊匹配
	AutoGroupTypeExact AutoGroupType = 2 //准确匹配
	AutoGroupTypeRegex AutoGroupType = 3 //正则匹配
)

const DefaultResponsesWebsocketMaxLifetimeSec = 60 * 60

type Channel struct {
	ID                               int                                       `json:"id" gorm:"primaryKey"`
	Name                             string                                    `json:"name" gorm:"unique;not null"`
	Type                             outbound.OutboundType                     `json:"type"`
	Enabled                          bool                                      `json:"enabled" gorm:"default:true"`
	BaseUrls                         []BaseUrl                                 `json:"base_urls" gorm:"serializer:json"`
	Keys                             []ChannelKey                              `json:"keys" gorm:"foreignKey:ChannelID"`
	Model                            string                                    `json:"model"`
	CustomModel                      string                                    `json:"custom_model"`
	ModelProtocols                   map[string]outbound.OutboundType          `json:"model_protocols,omitempty" gorm:"serializer:json"`
	Proxy                            bool                                      `json:"proxy" gorm:"default:false"`
	AutoSync                         bool                                      `json:"auto_sync" gorm:"default:false"`
	AutoGroup                        AutoGroupType                             `json:"auto_group" gorm:"default:0"`
	CustomHeader                     []CustomHeader                            `json:"custom_header" gorm:"serializer:json"`
	ParamOverride                    *string                                   `json:"param_override"`
	ChannelProxy                     *string                                   `json:"channel_proxy"`
	SystemPromptRoleOverride         transformerModel.SystemPromptRoleOverride `json:"system_prompt_role_override" gorm:"default:auto"`
	ResponsesWebsocketMaxLifetimeSec int                                       `json:"responses_websocket_max_lifetime_sec" gorm:"default:3600"`
	Stats                            *StatsChannel                             `json:"stats,omitempty" gorm:"foreignKey:ChannelID"`
	MatchRegex                       *string                                   `json:"match_regex"`
}

type BaseUrl struct {
	URL   string `json:"url"`
	Delay int    `json:"delay"`
}

type CustomHeader struct {
	HeaderKey   string `json:"header_key"`
	HeaderValue string `json:"header_value"`
}

type ChannelKey struct {
	ID               int     `json:"id" gorm:"primaryKey"`
	ChannelID        int     `json:"channel_id"`
	Enabled          bool    `json:"enabled" gorm:"default:true"`
	ChannelKey       string  `json:"channel_key"`
	RetryUntil       int64   `json:"retry_until,omitempty"`
	StatusCode       int     `json:"status_code"`
	LastUseTimeStamp int64   `json:"last_use_time_stamp"`
	TotalCost        float64 `json:"total_cost"`
	Remark           string  `json:"remark"`
}

// ChannelUpdateRequest 渠道更新请求 - 仅包含变更的数据
type ChannelUpdateRequest struct {
	ID                               int                                        `json:"id" binding:"required"`
	Name                             *string                                    `json:"name,omitempty"`
	Type                             *outbound.OutboundType                     `json:"type,omitempty"`
	Enabled                          *bool                                      `json:"enabled,omitempty"`
	BaseUrls                         *[]BaseUrl                                 `json:"base_urls,omitempty"`
	Model                            *string                                    `json:"model,omitempty"`
	CustomModel                      *string                                    `json:"custom_model,omitempty"`
	ModelProtocols                   *map[string]outbound.OutboundType          `json:"model_protocols,omitempty"`
	Proxy                            *bool                                      `json:"proxy,omitempty"`
	AutoSync                         *bool                                      `json:"auto_sync,omitempty"`
	AutoGroup                        *AutoGroupType                             `json:"auto_group,omitempty"`
	CustomHeader                     *[]CustomHeader                            `json:"custom_header,omitempty"`
	ChannelProxy                     *string                                    `json:"channel_proxy,omitempty"`
	ParamOverride                    *string                                    `json:"param_override,omitempty"`
	SystemPromptRoleOverride         *transformerModel.SystemPromptRoleOverride `json:"system_prompt_role_override,omitempty"`
	ResponsesWebsocketMaxLifetimeSec *int                                       `json:"responses_websocket_max_lifetime_sec,omitempty"`
	MatchRegex                       *string                                    `json:"match_regex,omitempty"`

	KeysToAdd    []ChannelKeyAddRequest    `json:"keys_to_add,omitempty"`
	KeysToUpdate []ChannelKeyUpdateRequest `json:"keys_to_update,omitempty"`
	KeysToDelete []int                     `json:"keys_to_delete,omitempty"`
}

type ChannelKeyAddRequest struct {
	Enabled    bool   `json:"enabled"`
	ChannelKey string `json:"channel_key" binding:"required"`
	Remark     string `json:"remark"`
}

type ChannelKeyUpdateRequest struct {
	ID         int     `json:"id" binding:"required"`
	Enabled    *bool   `json:"enabled,omitempty"`
	ChannelKey *string `json:"channel_key,omitempty"`
	Remark     *string `json:"remark,omitempty"`
}

// ChannelFetchModelRequest is used by /channel/fetch-model (not persisted).
type ChannelFetchModelRequest struct {
	Type    outbound.OutboundType `json:"type" binding:"required"`
	BaseURL string                `json:"base_url" binding:"required"`
	Key     string                `json:"key" binding:"required"`
	Proxy   bool                  `json:"proxy"`
}

// NormalizeChannelModelList trims, removes empty entries, and de-duplicates a
// comma-separated model configuration while preserving the first occurrence.
func NormalizeChannelModelList(models string) string {
	seen := make(map[string]struct{})
	normalized := make([]string, 0)
	for _, name := range strings.Split(models, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		normalized = append(normalized, name)
	}
	return strings.Join(normalized, ",")
}

// NormalizeChannelModelConfig normalizes both model lists and removes entries
// from the automatic list that are explicitly present in the custom list.
func NormalizeChannelModelConfig(autoModels, customModels string) (string, string) {
	autoModels = NormalizeChannelModelList(autoModels)
	customModels = NormalizeChannelModelList(customModels)
	customSet := make(map[string]struct{})
	for _, name := range strings.Split(customModels, ",") {
		if name != "" {
			customSet[name] = struct{}{}
		}
	}
	filteredAutoModels := make([]string, 0)
	for _, name := range strings.Split(autoModels, ",") {
		if name == "" {
			continue
		}
		if _, isCustom := customSet[name]; !isCustom {
			filteredAutoModels = append(filteredAutoModels, name)
		}
	}
	return strings.Join(filteredAutoModels, ","), customModels
}

// ChannelModelNames returns the effective model list. Custom models take
// precedence over automatically synchronized models with the same name.
func ChannelModelNames(autoModels, customModels string) []string {
	autoModels, customModels = NormalizeChannelModelConfig(autoModels, customModels)
	result := strings.Split(autoModels, ",")
	if autoModels == "" {
		result = nil
	}
	if customModels != "" {
		result = append(result, strings.Split(customModels, ",")...)
	}
	return result
}

func (c Channel) ModelProtocol(modelName string) outbound.OutboundType {
	if protocol, ok := c.ModelProtocols[modelName]; ok && outbound.IsChannelGrantType(protocol) {
		return protocol
	}
	return c.Type
}

func (c *Channel) GetBaseUrl() string {
	if c == nil || len(c.BaseUrls) == 0 {
		return ""
	}

	bestURL := ""
	bestDelay := 0
	bestSet := false

	for _, bu := range c.BaseUrls {
		if bu.URL == "" {
			continue
		}
		if !bestSet || bu.Delay < bestDelay {
			bestURL = bu.URL
			bestDelay = bu.Delay
			bestSet = true
		}
	}

	return bestURL
}

func NormalizeResponsesWebsocketMaxLifetimeSec(v int) int {
	if v <= 0 {
		return DefaultResponsesWebsocketMaxLifetimeSec
	}
	return v
}

func (c *Channel) GetResponsesWebsocketMaxLifetimeSec() int {
	if c == nil {
		return DefaultResponsesWebsocketMaxLifetimeSec
	}
	return NormalizeResponsesWebsocketMaxLifetimeSec(c.ResponsesWebsocketMaxLifetimeSec)
}

func (c *Channel) GetResponsesWebsocketMaxLifetime() time.Duration {
	return time.Duration(c.GetResponsesWebsocketMaxLifetimeSec()) * time.Second
}

func (c *Channel) GetChannelKey() ChannelKey {
	if c == nil || len(c.Keys) == 0 {
		return ChannelKey{}
	}

	nowSec := time.Now().Unix()

	best := ChannelKey{}
	bestCost := 0.0
	bestSet := false

	for _, k := range c.Keys {
		if !k.Enabled || k.ChannelKey == "" {
			continue
		}
		if k.CoolingDown(nowSec) {
			continue
		}
		if !bestSet || k.TotalCost < bestCost {
			best = k
			bestCost = k.TotalCost
			bestSet = true
		}
	}

	if !bestSet {
		return ChannelKey{}
	}
	return best
}

func (k ChannelKey) CoolingDown(now int64) bool {
	if k.RetryUntil > 0 {
		return now < k.RetryUntil
	}
	return k.StatusCode == 429 && k.LastUseTimeStamp > 0 && now-k.LastUseTimeStamp < 300
}
