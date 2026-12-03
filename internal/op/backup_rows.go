package op

import (
	"github.com/bluelightgit/octopus/internal/model"
	"gorm.io/gorm"
)

// A non-nil Enabled preserves false when restoring a row. GORM uses the
// database default for a zero bool on regular model creation.
func importChannels(tx *gorm.DB, channels []model.Channel) (int64, error) {
	type row struct {
		model.Channel `gorm:"embedded"`
		Enabled       *bool
	}
	restored := make([]row, 0, len(channels))
	for _, channel := range channels {
		restored = append(restored, row{Channel: channel, Enabled: &channel.Enabled})
	}
	return createDoNothing(tx.Table("channels"), restored)
}

func importChannelKeys(tx *gorm.DB, keys []model.ChannelKey) (int64, error) {
	type row struct {
		model.ChannelKey `gorm:"embedded"`
		Enabled          *bool
	}
	restored := make([]row, 0, len(keys))
	for _, key := range keys {
		restored = append(restored, row{ChannelKey: key, Enabled: &key.Enabled})
	}
	return createDoNothing(tx.Table("channel_keys"), restored)
}

func importAPIKeys(tx *gorm.DB, keys []model.APIKey) (int64, error) {
	type row struct {
		model.APIKey `gorm:"embedded"`
		Enabled      *bool
	}
	restored := make([]row, 0, len(keys))
	for _, key := range keys {
		restored = append(restored, row{APIKey: key, Enabled: &key.Enabled})
	}
	return createDoNothing(tx.Table("api_keys"), restored)
}
