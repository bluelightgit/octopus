package model

// ResponseBinding stores only opaque ownership and route identifiers, never credentials or content.
type ResponseBinding struct {
	Owner          int    `gorm:"primaryKey;autoIncrement:false"`
	Digest         string `gorm:"primaryKey;size:64"`
	GroupID        int
	GroupName      string
	ChannelID      int
	ChannelKeyID   int
	GrantID        int
	UpstreamModel  string
	EndpointDigest string
	ExpiresAt      int64 `gorm:"index"`
	Billed         bool
	ReservedUSD    StatsCost `gorm:"column:reserved_usd;not null;default:0"`
}
