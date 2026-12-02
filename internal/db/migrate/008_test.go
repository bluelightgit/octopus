package migrate

import (
	"path/filepath"
	"testing"

	"github.com/bluelightgit/octopus/internal/model"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestGroupGrantMigrationPreservesLegacyAndAllowsAdditionalMembers(t *testing.T) {
	conn, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "legacy.db")))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := conn.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	for _, stmt := range []string{
		"CREATE TABLE group_items (id integer primary key, group_id integer not null, channel_id integer not null, model_name text not null, priority integer, weight integer)",
		"CREATE UNIQUE INDEX idx_group_channel_model ON group_items (group_id, channel_id, model_name)",
		"INSERT INTO group_items VALUES (1, 1, 1, 'gpt-test', 3, 7)",
	} {
		if err := conn.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.AutoMigrate(&model.GroupItem{}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := dropLegacyGroupChannelModelIndex(conn); err != nil {
			t.Fatal(err)
		}
	}
	var legacy model.GroupItem
	if err := conn.First(&legacy, 1).Error; err != nil || legacy.ChannelGrantID != 0 || legacy.Weight != 7 || legacy.Priority != 3 {
		t.Fatalf("legacy member changed: %+v, %v", legacy, err)
	}
	for _, grantID := range []int{10, 11} {
		if err := conn.Create(&model.GroupItem{GroupID: 1, ChannelID: 1, ModelName: "gpt-test", ChannelGrantID: grantID}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.Create(&model.GroupItem{GroupID: 1, ChannelID: 1, ModelName: "gpt-test"}).Error; err == nil {
		t.Fatal("duplicate legacy member was accepted")
	}
}
