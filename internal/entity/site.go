package entity

import (
	"gorm.io/gorm"
)

type Site struct {
	gorm.Model
	Name string `gorm:"uniqueIndex;size:255"`
	Urls string

	// Quiet-hours digest configuration. The fixed product default is
	// 23:00-08:00 in the server/configured timezone.
	QuietHoursEnabled  bool   `gorm:"not null;default:false;index" json:"quiet_hours_enabled"`
	QuietHoursStart    string `gorm:"size:5;not null;default:23:00" json:"quiet_hours_start"`
	QuietHoursEnd      string `gorm:"size:5;not null;default:08:00" json:"quiet_hours_end"`
	QuietHoursTimezone string `gorm:"size:64" json:"quiet_hours_timezone,omitempty"`
}

func (s Site) IsEmpty() bool {
	return s.ID == 0
}
