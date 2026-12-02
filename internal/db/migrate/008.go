package migrate

import (
	"github.com/bluelightgit/octopus/internal/model"
	"gorm.io/gorm"
)

func init() {
	RegisterAfterAutoMigration(Migration{Version: 8, Up: dropLegacyGroupChannelModelIndex})
}

func dropLegacyGroupChannelModelIndex(db *gorm.DB) error {
	if db.Migrator().HasIndex(&model.GroupItem{}, "idx_group_channel_model") {
		return db.Migrator().DropIndex(&model.GroupItem{}, "idx_group_channel_model")
	}
	return nil
}
