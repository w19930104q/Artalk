package entity

import (
	"gorm.io/gorm"
)

type Comment struct {
	gorm.Model

	Content string

	// Composite index supports the public page scope (site_name + page_key).
	PageKey  string `gorm:"index;index:idx_comments_site_page,priority:2;size:255"`
	SiteName string `gorm:"index;index:idx_comments_site_page,priority:1;size:255"`

	// SHA-256 of the decoded browser secret. Empty means no guest proof; never
	// infer ownership for legacy/imported comments from their name or email.
	// Internal persistence only: not part of the public comment/transfer format.
	GuestTokenHash string `gorm:"index;size:64;not null;default:''" json:"-"`

	UserID     uint `gorm:"index"`
	IsVerified bool `gorm:"default:false"`
	UA         string
	IP         string

	Rid uint `gorm:"index"` // Parent Node ID

	IsCollapsed bool `gorm:"default:false"`
	IsPending   bool `gorm:"default:false"`
	IsPinned    bool `gorm:"default:false"`

	VoteUp   int
	VoteDown int

	RootID uint `gorm:"index"` // Root Node ID (can be derived from `Rid`)

	// Associated Page
	//
	// Use Composite Foreign Keys for multiple-site support.
	Page *Page `gorm:"foreignKey:page_key,site_name;references:key,site_name"`

	// Associated User
	User *User `gorm:"foreignKey:user_id;references:id"`
}

func (c Comment) IsEmpty() bool {
	return c.ID == 0
}

func (c Comment) IsAllowReply() bool {
	return !c.IsCollapsed && !c.IsPending
}
