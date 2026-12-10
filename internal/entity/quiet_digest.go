package entity

import (
	"time"

	"gorm.io/gorm"
)

const (
	// QuietDigestStatusPending means the comment is waiting for its window end.
	QuietDigestStatusPending = "pending"
	// QuietDigestStatusSent means the due digest batch was dispatched.
	QuietDigestStatusSent = "sent"
)

// QuietDigestItem is one comment deferred by a site's quiet-hours switch.
//
// Rows are durable so a process restart still delivers the digest after the
// scheduled window end. One row exists per comment; the digest renderer groups
// rows by site and window end.
type QuietDigestItem struct {
	gorm.Model

	SiteID   uint   `gorm:"index:idx_quiet_digest_site_window"`
	SiteName string `gorm:"size:255;index"`

	WindowStart time.Time `gorm:"index"`
	WindowEnd   time.Time `gorm:"index:idx_quiet_digest_site_window"`

	CommentID uint `gorm:"uniqueIndex:uniq_quiet_digest_comment"`

	Status    string     `gorm:"size:16;not null;default:pending;index"`
	Attempts  int        `gorm:"not null;default:0"`
	LastError string     `gorm:"size:1000"`
	SentAt    *time.Time `gorm:"index"`
}

func (q QuietDigestItem) IsEmpty() bool {
	return q.ID == 0
}
