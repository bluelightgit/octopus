package model

import "github.com/bluelightgit/octopus/internal/transformer/outbound"

const ChannelGrantFollowModelProtocol outbound.OutboundType = -1

// ChannelGrant binds an upstream model and protocol to one credential.
// Its identity is immutable so existing groups and sessions retain their route.
type ChannelGrant struct {
	ID           int                   `json:"id" gorm:"primaryKey"`
	ChannelID    int                   `json:"channel_id" gorm:"not null;uniqueIndex:idx_channel_grant_route,priority:1"`
	ChannelKeyID int                   `json:"channel_key_id" gorm:"not null;uniqueIndex:idx_channel_grant_route,priority:2"`
	ModelName    string                `json:"model_name" gorm:"size:255;not null;uniqueIndex:idx_channel_grant_route,priority:3"`
	OutboundType outbound.OutboundType `json:"outbound_type" gorm:"not null;uniqueIndex:idx_channel_grant_route,priority:4"`
}

type ChannelGrantView struct {
	ChannelGrant
	EffectiveOutboundType outbound.OutboundType `json:"effective_outbound_type"`
	ChannelName           string                `json:"channel_name"`
	KeyRemark             string                `json:"key_remark"`
	Available             bool                  `json:"available"`
}

func (grant ChannelGrant) Protocol(channel Channel) outbound.OutboundType {
	if grant.OutboundType == ChannelGrantFollowModelProtocol {
		return channel.ModelProtocol(grant.ModelName)
	}
	return grant.OutboundType
}
