package op

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/bluelightgit/octopus/internal/utils/cache"
	"gorm.io/gorm"
)

var channelGrantCache = cache.New[int, model.ChannelGrant](16)
var channelGrantConfigMu sync.Mutex

func ChannelGrantGet(id int) (model.ChannelGrant, bool) {
	return channelGrantCache.Get(id)
}

func ChannelGrantList() []model.ChannelGrantView {
	views := make([]model.ChannelGrantView, 0, channelGrantCache.Len())
	for _, grant := range channelGrantCache.GetAll() {
		channel, channelOK := channelCache.Get(grant.ChannelID)
		key, keyOK := channelKeyCache.Get(grant.ChannelKeyID)
		views = append(views, model.ChannelGrantView{
			ChannelGrant:          grant,
			EffectiveOutboundType: grant.Protocol(channel),
			ChannelName:           channel.Name,
			KeyRemark:             key.Remark,
			Available:             channelOK && channel.Enabled && keyOK && key.ChannelID == grant.ChannelID && key.Enabled && key.ChannelKey != "",
		})
	}
	slices.SortFunc(views, func(a, b model.ChannelGrantView) int { return a.ID - b.ID })
	return views
}

func ChannelGrantCreate(ctx context.Context, grant *model.ChannelGrant) error {
	channelGrantConfigMu.Lock()
	defer channelGrantConfigMu.Unlock()
	grant.ID = 0
	grant.ModelName = strings.TrimSpace(grant.ModelName)
	conn := db.GetDB().WithContext(ctx)
	if err := validateChannelGrant(conn, *grant); err != nil {
		return err
	}
	if err := conn.Create(grant).Error; err != nil {
		return err
	}
	channelGrantCache.Set(grant.ID, *grant)
	return nil
}

func ChannelGrantDelete(ctx context.Context, id int) error {
	channelGrantConfigMu.Lock()
	defer channelGrantConfigMu.Unlock()
	if _, exists := channelGrantCache.Get(id); !exists {
		return fmt.Errorf("channel grant not found")
	}
	var groupIDs []int
	if err := db.GetDB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		groupIDs, err = deleteChannelGrantRows(tx, []int{id})
		return err
	}); err != nil {
		return err
	}
	channelGrantCache.Del(id)
	return groupRefreshCacheByIDs(groupIDs, ctx)
}

func deleteChannelGrantRows(tx *gorm.DB, ids []int) ([]int, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var groupIDs []int
	if err := tx.Model(&model.GroupItem{}).Where("channel_grant_id IN ?", ids).Distinct().Pluck("group_id", &groupIDs).Error; err != nil {
		return nil, err
	}
	if err := tx.Where("channel_grant_id IN ?", ids).Delete(&model.GroupItem{}).Error; err != nil {
		return nil, err
	}
	return groupIDs, tx.Delete(&model.ChannelGrant{}, ids).Error
}

func validateChannelGrant(tx *gorm.DB, grant model.ChannelGrant) error {
	followsModel := grant.OutboundType == model.ChannelGrantFollowModelProtocol
	if grant.ChannelID <= 0 || grant.ChannelKeyID <= 0 || strings.TrimSpace(grant.ModelName) == "" || len(grant.ModelName) > 255 || (!followsModel && !outbound.IsChannelGrantType(grant.OutboundType)) {
		return fmt.Errorf("invalid channel grant")
	}
	var key model.ChannelKey
	if err := tx.Select("id").Where("id = ? AND channel_id = ?", grant.ChannelKeyID, grant.ChannelID).Take(&key).Error; err != nil {
		return fmt.Errorf("channel grant requires a key belonging to its channel: %w", err)
	}
	if followsModel {
		var channel model.Channel
		if err := tx.Select("model", "custom_model").First(&channel, grant.ChannelID).Error; err != nil {
			return err
		}
		if !slices.Contains(model.ChannelModelNames(channel.Model, channel.CustomModel), grant.ModelName) {
			return fmt.Errorf("save the model on the channel before selecting its key")
		}
	}
	return nil
}

func bindChannelGrant(tx *gorm.DB, item *model.GroupItem) error {
	if item.ChannelGrantID == 0 {
		if item.ChannelID <= 0 || strings.TrimSpace(item.ModelName) == "" {
			return fmt.Errorf("group member requires a channel and model")
		}
		return nil
	}
	var grant model.ChannelGrant
	if err := tx.Where("id = ?", item.ChannelGrantID).Take(&grant).Error; err != nil {
		return fmt.Errorf("channel grant not found: %w", err)
	}
	if item.ChannelID != 0 && item.ChannelID != grant.ChannelID || item.ModelName != "" && item.ModelName != grant.ModelName {
		return fmt.Errorf("group member does not match its channel grant")
	}
	item.ChannelID = grant.ChannelID
	item.ModelName = grant.ModelName
	return nil
}

func channelGrantRefreshCache(ctx context.Context) error {
	var grants []model.ChannelGrant
	if err := db.GetReadDB().WithContext(ctx).Find(&grants).Error; err != nil {
		return err
	}
	channelGrantCache.Clear()
	for _, grant := range grants {
		channelGrantCache.Set(grant.ID, grant)
	}
	return nil
}
