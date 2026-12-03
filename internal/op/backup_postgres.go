package op

import (
	"database/sql"
	"fmt"
	"strconv"

	"github.com/bluelightgit/octopus/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Hold the write locks through the sequence updates so new IDs can only be
// assigned after imported rows and sequence positions become visible together.
func lockPostgresBackupSequences(tx *gorm.DB, dump *model.DBDump) ([]string, error) {
	if tx.Dialector.Name() != "postgres" {
		return nil, nil
	}
	var locked []string
	for _, table := range []struct {
		name string
		rows int
	}{
		{"channels", len(dump.Channels)},
		{"channel_keys", len(dump.ChannelKeys)},
		{"channel_grants", len(dump.ChannelGrants)},
		{"groups", len(dump.Groups)},
		{"group_items", len(dump.GroupItems)},
		{"api_keys", len(dump.APIKeys)},
		{"stats_models", len(dump.StatsModel)},
	} {
		if table.rows == 0 || (table.name == "stats_models" && !dump.IncludeStats) {
			continue
		}
		if err := tx.Exec("LOCK TABLE ? IN SHARE ROW EXCLUSIVE MODE", clause.Table{Name: table.name}).Error; err != nil {
			return nil, fmt.Errorf("lock %s for import: %w", table.name, err)
		}
		locked = append(locked, table.name)
	}
	return locked, nil
}

func advancePostgresBackupSequences(tx *gorm.DB, tables []string) error {
	for _, table := range tables {
		if err := advancePostgresBackupSequence(tx, table); err != nil {
			return fmt.Errorf("advance sequence for %s: %w", table, err)
		}
	}
	return nil
}

func advancePostgresBackupSequence(tx *gorm.DB, table string) error {
	var sequence sql.NullString
	if err := tx.Raw("SELECT pg_get_serial_sequence(?, 'id')", table).Row().Scan(&sequence); err != nil {
		return err
	}
	if !sequence.Valid {
		return nil
	}

	var maxID int64
	if err := tx.Raw("SELECT COALESCE(MAX(id), 0) FROM ?", clause.Table{Name: table}).Row().Scan(&maxID); err != nil {
		return err
	}
	// pg_get_serial_sequence returns a schema-qualified, quoted identifier.
	var lastValue int64
	var called bool
	if err := tx.Raw("SELECT last_value, is_called FROM "+sequence.String).
		Row().Scan(&lastValue, &called); err != nil {
		return err
	}
	if lastValue > maxID || (lastValue == maxID && called) {
		return nil
	}

	next := strconv.FormatInt(maxID+1, 10)
	return tx.Exec("ALTER SEQUENCE " + sequence.String + " RESTART WITH " + next).Error
}
