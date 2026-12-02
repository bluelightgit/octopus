package op

import (
	"context"
	"time"

	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ConsumeMediaRequest atomically reserves one request from the UTC daily limit.
func ConsumeMediaRequest(ctx context.Context, keyID, limit int) (bool, error) {
	if limit <= 0 {
		return true, nil
	}
	conn := db.GetDB().WithContext(ctx)
	row := model.APIKeyMediaUsage{APIKeyID: keyID, Day: time.Now().UTC().Format(time.DateOnly)}
	if err := conn.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return false, err
	}
	result := conn.Model(&model.APIKeyMediaUsage{}).
		Where("api_key_id = ? AND day = ? AND requests < ?", row.APIKeyID, row.Day, limit).
		UpdateColumn("requests", gorm.Expr("requests + ?", 1))
	return result.RowsAffected == 1, result.Error
}
