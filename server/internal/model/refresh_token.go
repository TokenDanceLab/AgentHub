package model

import (
	"time"

	"gorm.io/gorm"

	"github.com/TokenDanceLab/AgentHub/server/internal/uuidv7"
)

type RefreshToken struct {
	ID         string `gorm:"primaryKey;type:uuid" json:"id"`
	UserID     string `gorm:"type:uuid;not null;index:idx_rt_user_device,unique" json:"user_id"`
	DeviceType string `gorm:"type:varchar(16);not null;index:idx_rt_user_device,unique" json:"device_type"`
	DeviceID   string `gorm:"type:uuid;not null;index:idx_rt_user_device,unique" json:"device_id"`
	// UserIdentityID pins the refresh chain to the exact external identity
	// that authenticated it. Null legacy rows are intentionally unusable.
	UserIdentityID *string   `gorm:"column:user_identity_id;type:uuid;index:idx_refresh_tokens_user_identity_id" json:"-"`
	OIDCClientID   string    `gorm:"column:oidc_client_id;size:255;not null;default:''" json:"-"`
	TokenHash      string    `gorm:"type:varchar(128);uniqueIndex;not null" json:"-"`
	ExpiresAt      time.Time `gorm:"not null" json:"expires_at"`
	Revoked        bool      `gorm:"not null;default:false" json:"revoked"`
	CreatedAt      time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (r *RefreshToken) BeforeCreate(tx *gorm.DB) error {
	id, err := uuidv7.New()
	if err != nil {
		return err
	}
	r.ID = id
	return nil
}
