package model

type APIKey struct {
	ID              int     `json:"id" gorm:"primaryKey"`
	Name            string  `json:"name" gorm:"not null"`
	APIKey          string  `json:"api_key" gorm:"not null"`
	Enabled         bool    `json:"enabled" gorm:"default:true"`
	ExpireAt        int64   `json:"expire_at,omitempty"`
	MaxCost         float64 `json:"max_cost,omitempty"`
	MaxConcurrent   int     `json:"max_concurrent" binding:"min=0"`
	MaxSockets      int     `json:"max_sockets" binding:"min=0"`
	RPM             int     `json:"rpm" binding:"min=0"`
	TPM             int     `json:"tpm" binding:"min=0"`
	DailyBudget     float64 `json:"daily_budget" binding:"min=0"`
	MonthlyBudget   float64 `json:"monthly_budget" binding:"min=0"`
	MediaDailyLimit *int    `json:"media_daily_limit,omitempty" binding:"omitempty,min=0"`
	SupportedModels string  `json:"supported_models,omitempty"`
}

type APIKeyMediaUsage struct {
	APIKeyID int    `json:"api_key_id" gorm:"primaryKey;autoIncrement:false"`
	Day      string `json:"day" gorm:"size:10;primaryKey"`
	Requests int    `json:"requests" gorm:"not null;default:0"`
}

// APIKeySpend retains daily settlement totals independently of log retention.
type APIKeySpend struct {
	APIKeyID int    `gorm:"primaryKey;autoIncrement:false"`
	Day      string `gorm:"size:10;primaryKey"`
	Amount   float64
}
