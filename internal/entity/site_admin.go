package entity

import "gorm.io/gorm"

// SiteAdmin is the assignment between an administrator and the sites they may
// moderate. A user with IsAdmin=true and no assignments retains the legacy
// global-administrator behavior for backward compatibility.
type SiteAdmin struct {
	gorm.Model
	SiteID uint `gorm:"not null;uniqueIndex:idx_site_admin_user,priority:1"`
	UserID uint `gorm:"not null;uniqueIndex:idx_site_admin_user,priority:2"`
}

func (SiteAdmin) IsEmpty() bool {
	return false
}
