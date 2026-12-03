package op

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/bluelightgit/octopus/internal/body"
	"github.com/bluelightgit/octopus/internal/conf"
	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/db/migrate"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const migrationInputCost = 100.000001
const migrationOutputCost = 0.123456789

func seedSQLiteMigrationArchive(t *testing.T, logCount int) *bytes.Reader {
	t.Helper()
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "source.db"), false); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	conn := db.GetDB()
	channel := &model.Channel{
		ID: 1, Name: "disabled-channel", Type: outbound.OutboundTypeOpenAIChat,
		Model: "upstream-model", ModelProtocols: map[string]outbound.OutboundType{
			"upstream-model": outbound.OutboundTypeOpenAIImageGeneration,
		},
	}
	key := &model.ChannelKey{ID: 1, ChannelID: 1, ChannelKey: "fixture-upstream-key"}
	grant := &model.ChannelGrant{
		ID: 1, ChannelID: 1, ChannelKeyID: 1, ModelName: "upstream-model",
		OutboundType: model.ChannelGrantFollowModelProtocol,
	}
	group := &model.Group{ID: 1, Name: "fixture-group"}
	groupItems := []model.GroupItem{
		{ID: 1, GroupID: 1, ChannelID: 1, ModelName: "upstream-model"},
		{ID: 2, GroupID: 1, ChannelID: 1, ModelName: "upstream-model", ChannelGrantID: 1},
	}
	apiKey := &model.APIKey{ID: 1, Name: "disabled-key", APIKey: "fixture-caller-key"}
	limit := 4
	apiKey.MediaDailyLimit = &limit

	for _, row := range []any{
		channel, key, grant, group, &groupItems, apiKey,
		&model.APIKeyMediaUsage{APIKeyID: 1, Day: "2026-12-03", Requests: 3},
		&model.StatsTotal{ID: 1, StatsMetrics: model.StatsMetrics{InputCost: migrationInputCost, OutputCost: migrationOutputCost}},
		&model.StatsHourly{Hour: 0, Date: "20261203", StatsMetrics: model.StatsMetrics{InputCost: migrationInputCost}},
		&model.StatsModel{ID: 1, Name: "upstream-model", ChannelID: 1},
	} {
		if err := conn.Create(row).Error; err != nil {
			t.Fatalf("seed %T: %v", row, err)
		}
	}
	for _, row := range []any{channel, key, apiKey} {
		if err := conn.Model(row).UpdateColumn("enabled", false).Error; err != nil {
			t.Fatalf("disable %T: %v", row, err)
		}
	}

	conf.AppConfig.RelayBodyStorage = conf.RelayBodyStorage{Enabled: true, Directory: t.TempDir()}
	capture := body.NewCapture(body.Config{
		Enabled: true, ExternalOnly: true, Directory: conf.AppConfig.RelayBodyStorage.Directory,
	})
	if err := capture.Write([]byte("historical relay body")); err != nil {
		t.Fatal(err)
	}
	artifact, err := capture.Finish()
	if err != nil {
		t.Fatal(err)
	}
	logs := make([]model.RelayLog, logCount)
	for i := range logs {
		logs[i] = model.RelayLog{ID: int64(i + 1), Time: int64(i + 1)}
	}
	logs[0].RequestBodyRef = artifact.Ref
	logs[0].RequestBodySize = artifact.Size
	logs[0].RequestBodySHA256 = artifact.SHA256
	if err := conn.CreateInBatches(&logs, 100).Error; err != nil {
		t.Fatal(err)
	}

	var archive bytes.Buffer
	if err := DBExportArchive(t.Context(), true, true, true, &archive); err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(archive.Bytes())
}

func checkRestoredSQLiteArchive(t *testing.T, archive *bytes.Reader, logCount int) {
	t.Helper()
	conf.AppConfig.RelayBodyStorage.Directory = t.TempDir()
	for range 2 {
		if _, err := DBImportArchive(t.Context(), archive, archive.Size()); err != nil {
			t.Fatal(err)
		}
	}
	conn := db.GetDB()
	var channel model.Channel
	var key model.ChannelKey
	var apiKey model.APIKey
	var usage model.APIKeyMediaUsage
	var total model.StatsTotal
	var hourly model.StatsHourly
	var items []model.GroupItem
	for _, row := range []any{&channel, &key, &apiKey, &usage, &total, &hourly} {
		if err := conn.First(row).Error; err != nil {
			t.Fatalf("read restored %T: %v", row, err)
		}
	}
	if channel.Enabled || key.Enabled || apiKey.Enabled {
		t.Fatal("restore enabled a disabled channel, channel key, or caller key")
	}
	if channel.ModelProtocol("upstream-model") != outbound.OutboundTypeOpenAIImageGeneration {
		t.Fatal("restore lost the per-model protocol")
	}
	if apiKey.MediaDailyLimit == nil || *apiKey.MediaDailyLimit != 4 || usage.APIKeyID != 1 || usage.Requests != 3 {
		t.Fatal("restore lost the media limit or the reservations already used")
	}
	if total.InputCost != migrationInputCost || total.OutputCost != migrationOutputCost || hourly.Hour != 0 || hourly.InputCost != migrationInputCost {
		t.Fatalf("restore changed stats: %+v %+v", total, hourly)
	}
	if err := conn.Order("id").Find(&items).Error; err != nil || len(items) != 2 || items[0].ChannelGrantID != 0 || items[1].ChannelGrantID != 1 {
		t.Fatalf("restore changed legacy and explicit group members: %+v err=%v", items, err)
	}
	var actualCount int64
	if err := conn.Model(&model.RelayLog{}).Count(&actualCount).Error; err != nil || actualCount != int64(logCount) {
		t.Fatalf("restored relay logs = %d, want %d, err=%v", actualCount, logCount, err)
	}
	reader, _, err := RelayLogBodyOpen(t.Context(), 1, "request")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil || string(raw) != "historical relay body" {
		t.Fatalf("restore lost the historical log original: %q err=%v", raw, err)
	}
}

func TestSQLiteBackupPreservesStoredValues(t *testing.T) {
	previous := conf.AppConfig.RelayBodyStorage
	t.Cleanup(func() { conf.AppConfig.RelayBodyStorage = previous })
	archive := seedSQLiteMigrationArchive(t, 1)
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "target.db"), false); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	checkRestoredSQLiteArchive(t, archive, 1)
}

func scopedPostgresMigrationDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("OCTOPUS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("requires OCTOPUS_TEST_POSTGRES_DSN for an isolated PostgreSQL test")
	}
	endpoint, err := url.Parse(dsn)
	if err != nil || endpoint.Host == "" {
		t.Fatal("OCTOPUS_TEST_POSTGRES_DSN must be a PostgreSQL URL")
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	var suffix [8]byte
	_, _ = rand.Read(suffix[:])
	schema := fmt.Sprintf("octopus_migration_test_%x", suffix)
	if err := admin.Exec("CREATE SCHEMA ?", clause.Table{Name: schema}).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := admin.Exec("DROP SCHEMA ? CASCADE", clause.Table{Name: schema}).Error; err != nil {
			t.Errorf("clean up migration test schema: %v", err)
		}
		if pool, err := admin.DB(); err == nil {
			_ = pool.Close()
		}
	})
	params := endpoint.Query()
	params.Set("search_path", schema)
	endpoint.RawQuery = params.Encode()
	return endpoint.String()
}

func TestPostgresUpgradeAndRestoreSQLiteArchive(t *testing.T) {
	dsn := scopedPostgresMigrationDSN(t)
	previous := conf.AppConfig.RelayBodyStorage
	t.Cleanup(func() { conf.AppConfig.RelayBodyStorage = previous })

	legacy, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	statsModels := []any{
		&model.StatsTotal{}, &model.StatsDaily{}, &model.StatsHourly{},
		&model.StatsChannel{}, &model.StatsAPIKey{}, &model.StatsModel{},
	}
	if err := legacy.AutoMigrate(statsModels...); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"stats_totals", "stats_dailies", "stats_hourlies", "stats_channels", "stats_api_keys", "stats_models"} {
		if err := legacy.Exec("ALTER TABLE ? ALTER COLUMN input_cost TYPE real, ALTER COLUMN output_cost TYPE real", clause.Table{Name: table}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := legacy.Exec("CREATE TABLE group_items (id bigserial PRIMARY KEY, group_id bigint NOT NULL, channel_id bigint NOT NULL, model_name text NOT NULL)").Error; err != nil {
		t.Fatal(err)
	}
	if err := legacy.Exec("CREATE UNIQUE INDEX idx_group_channel_model ON group_items (group_id, channel_id, model_name)").Error; err != nil {
		t.Fatal(err)
	}
	if err := legacy.Exec("INSERT INTO stats_totals (id, input_cost, output_cost) VALUES (1, ?, ?)", float64(migrationInputCost), float64(migrationOutputCost)).Error; err != nil {
		t.Fatal(err)
	}
	pool, err := legacy.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}

	if err := db.InitDB("postgres", dsn, false); err != nil {
		t.Fatal(err)
	}
	conn := db.GetDB()
	var migration migrate.MigrationRecord
	if err := conn.First(&migration, 9).Error; err != nil || migration.Status != migrate.MigrationRecordStatusSuccess {
		t.Fatalf("cost migration did not complete: %+v err=%v", migration, err)
	}
	if conn.Migrator().HasIndex(&model.GroupItem{}, "idx_group_channel_model") {
		t.Fatal("the legacy group index was not dropped")
	}
	for _, table := range statsModels {
		columns, err := conn.Migrator().ColumnTypes(table)
		if err != nil {
			t.Fatal(err)
		}
		checked := 0
		for _, col := range columns {
			if col.Name() != "input_cost" && col.Name() != "output_cost" {
				continue
			}
			if col.DatabaseTypeName() != "float8" {
				t.Errorf("%T.%s persisted as %s", table, col.Name(), col.DatabaseTypeName())
			}
			checked++
		}
		if checked != 2 {
			t.Errorf("%T had %d cost columns", table, checked)
		}
	}
	var oldTotal model.StatsTotal
	if err := conn.First(&oldTotal, 1).Error; err != nil || oldTotal.InputCost != model.StatsCost(float32(migrationInputCost)) ||
		oldTotal.OutputCost != model.StatsCost(float32(migrationOutputCost)) {
		t.Fatalf("widening changed existing values: %+v, err=%v", oldTotal, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	const logCount = 2050
	archive := seedSQLiteMigrationArchive(t, logCount)
	if err := db.InitDB("postgres", dsn, false); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	checkRestoredSQLiteArchive(t, archive, logCount)

	conn = db.GetDB()
	for _, row := range []any{
		&model.Channel{Name: "new-channel"},
		&model.ChannelKey{ChannelID: 1, ChannelKey: "new-fixture-key"},
		&model.ChannelGrant{ChannelID: 1, ChannelKeyID: 1, ModelName: "other-model"},
		&model.Group{Name: "new-group"},
		&model.GroupItem{GroupID: 1, ChannelID: 1, ModelName: "other-model"},
		&model.APIKey{Name: "new-api-key", APIKey: "new-fixture-caller-key"},
		&model.StatsModel{Name: "other-model", ChannelID: 1},
	} {
		if err := conn.Create(row).Error; err != nil {
			t.Fatalf("insert after restore %T: %v", row, err)
		}
	}
}
