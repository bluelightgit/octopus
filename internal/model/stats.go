package model

import (
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// StatsCost stores a binary64 amount and selects a matching PostgreSQL column.
type StatsCost float64

func (StatsCost) GormDBDataType(db *gorm.DB, _ *schema.Field) string {
	if db.Dialector.Name() == "postgres" {
		return "double precision"
	}
	return "real"
}

type StatsMetrics struct {
	InputToken     int64     `json:"input_token" gorm:"bigint"`
	OutputToken    int64     `json:"output_token" gorm:"bigint"`
	InputCost      StatsCost `json:"input_cost"`
	OutputCost     StatsCost `json:"output_cost"`
	WaitTime       int64     `json:"wait_time" gorm:"bigint"`
	RequestSuccess int64     `json:"request_success" gorm:"bigint"`
	RequestFailed  int64     `json:"request_failed" gorm:"bigint"`
}

type StatsTotal struct {
	ID int `gorm:"primaryKey"`
	StatsMetrics
}

type StatsHourly struct {
	Hour int    `json:"hour" gorm:"primaryKey;autoIncrement:false"`
	Date string `json:"date" gorm:"not null"` // 记录最后更新日期，格式：20060102
	StatsMetrics
}

type StatsDaily struct {
	Date string `json:"date" gorm:"primaryKey"`
	StatsMetrics
}

type StatsModel struct {
	ID        int    `json:"id" gorm:"primaryKey"`
	Name      string `json:"name" gorm:"not null"`
	ChannelID int    `json:"channel_id" gorm:"not null"`
	StatsMetrics
}

type StatsChannel struct {
	ChannelID int `json:"channel_id" gorm:"primaryKey"`
	StatsMetrics
}

type StatsAPIKey struct {
	APIKeyID int `json:"api_key_id" gorm:"primaryKey"`
	StatsMetrics
}

func (s StatsMetrics) TotalCost() float64 {
	return float64(s.InputCost + s.OutputCost)
}

// Add aggregates another StatsMetrics into the current one.
func (s *StatsMetrics) Add(delta StatsMetrics) {
	s.InputToken += delta.InputToken
	s.OutputToken += delta.OutputToken
	s.InputCost += delta.InputCost
	s.OutputCost += delta.OutputCost
	s.WaitTime += delta.WaitTime
	s.RequestSuccess += delta.RequestSuccess
	s.RequestFailed += delta.RequestFailed
}
