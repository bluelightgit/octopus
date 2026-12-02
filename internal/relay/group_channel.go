package relay

import (
	"context"
	"fmt"

	dbmodel "github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
)

// groupItemChannel resolves the effective protocol on a request-local channel copy.
// A key ID of zero keeps credential selection automatic for legacy members.
func groupItemChannel(ctx context.Context, item dbmodel.GroupItem) (*dbmodel.Channel, int, error) {
	channel, err := op.ChannelGet(item.ChannelID, ctx)
	if err != nil {
		return channel, 0, err
	}
	if item.ChannelGrantID == 0 {
		channel.Type = channel.ModelProtocol(item.ModelName)
		return channel, 0, nil
	}
	grant, ok := op.ChannelGrantGet(item.ChannelGrantID)
	if !ok || grant.ChannelID != item.ChannelID || grant.ModelName != item.ModelName || grant.ChannelKeyID <= 0 {
		return nil, 0, fmt.Errorf("channel grant %d is unavailable", item.ChannelGrantID)
	}
	channel.Type = grant.Protocol(*channel)
	return channel, grant.ChannelKeyID, nil
}
