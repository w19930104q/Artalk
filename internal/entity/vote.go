package entity

import (
	"strings"
	"time"

	"gorm.io/gorm"
)

type VoteType string

const (
	VoteTypeCommentUp   VoteType = "comment_up"
	VoteTypeCommentDown VoteType = "comment_down"
	VoteTypePageUp      VoteType = "page_up"
	VoteTypePageDown    VoteType = "page_down"
)

type Vote struct {
	ID        uint      `gorm:"primarykey"`
	CreatedAt time.Time `gorm:"index:idx_votes_hot_window,priority:2"`
	UpdatedAt time.Time
	DeletedAt gorm.DeletedAt `gorm:"index"`

	TargetID uint     `gorm:"index;index:idx_votes_hot_window,priority:3"` // 投票对象
	Type     VoteType `gorm:"index;index:idx_votes_hot_window,priority:1"`

	UserID uint `gorm:"index"` // 投票者
	UA     string
	IP     string
}

func (v *Vote) IsEmpty() bool {
	return v.ID == 0
}

func (v *Vote) IsUp() bool {
	return strings.HasSuffix(string(v.Type), "_up")
}
