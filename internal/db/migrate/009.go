package migrate

import (
	"fmt"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func init() {
	RegisterBeforeAutoMigration(Migration{Version: 9, Up: widenPostgresStatsCosts})
}

// Widening preserves the original float4 value in existing statistics.
func widenPostgresStatsCosts(db *gorm.DB) error {
	if db.Dialector.Name() != "postgres" {
		return nil
	}

	return db.Transaction(func(tx *gorm.DB) error {
		for _, table := range []string{
			"stats_totals", "stats_dailies", "stats_hourlies", "stats_models", "stats_channels", "stats_api_keys",
		} {
			var cols []string
			if err := tx.Raw(`
				SELECT attname FROM pg_attribute
				WHERE attrelid = to_regclass(?) AND atttypid = 'real'::regtype
					AND NOT attisdropped AND attname IN ('input_cost', 'output_cost')
			`, table).Scan(&cols).Error; err != nil {
				return fmt.Errorf("inspect costs in %s: %w", table, err)
			}
			if len(cols) == 0 {
				continue
			}

			var segments []string
			var args []any
			args = append(args, clause.Table{Name: table})
			for _, col := range cols {
				segments = append(segments, "ALTER COLUMN ? TYPE double precision")
				args = append(args, clause.Column{Name: col})
			}
			if err := tx.Exec("ALTER TABLE ? "+strings.Join(segments, ", "), args...).Error; err != nil {
				return fmt.Errorf("widen costs in %s: %w", table, err)
			}
		}
		return nil
	})
}
