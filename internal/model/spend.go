package model

// Hours are UTC. A single row per channel and hour is independent of body retention.
type ChannelSpend struct {
	ChannelID int    `gorm:"primaryKey;autoIncrement:false"`
	Hour      string `gorm:"size:13;primaryKey;index"`
	Amount    StatsCost
}
