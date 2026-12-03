package model

type APIKey struct {
	ID              int     `json:"id" gorm:"primaryKey"`
	Name            string  `json:"name" gorm:"not null"`
	APIKey          string  `json:"api_key" gorm:"not null"`
	Enabled         bool    `json:"enabled" gorm:"default:true"`
	ExpireAt        int64   `json:"expire_at,omitempty"`
	MaxCost         float64 `json:"max_cost,omitempty"`
	MediaDailyLimit *int    `json:"media_daily_limit,omitempty" binding:"omitempty,min=0"`
	SupportedModels string  `json:"supported_models,omitempty"`
}

type APIKeyMediaUsage struct {
	APIKeyID int    `json:"api_key_id" gorm:"primaryKey;autoIncrement:false"`
	Day      string `json:"day" gorm:"size:10;primaryKey"`
	Requests int    `json:"requests" gorm:"not null;default:0"`
}
