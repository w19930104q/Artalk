package handler

import (
	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/server/common"
)

// canViewBlockedContent decides whether a viewer may read the raw body of a
// blocked comment. Blocked rows stay in lists and counts to preserve floor
// positions; only their content is masked for unauthorized readers.
func canViewBlockedContent(dto entity.CommentDTO, user entity.User, scope common.SiteScope, guestTokenHash string) bool {
	if !dto.IsBlocked {
		return true
	}
	if user.IsAdmin && scope.CanManageSite(dto.SiteName) {
		return true
	}
	if user.ID != 0 && user.ID == dto.UserID {
		return true
	}
	return guestTokenHash != "" && guestTokenHash == dto.GuestTokenHash
}

func redactBlockedComment(dto *entity.CommentDTO, user entity.User, scope common.SiteScope, guestTokenHash string) {
	if canViewBlockedContent(*dto, user, scope, guestTokenHash) {
		return
	}
	dto.Content = ""
	dto.ContentMarked = ""
}

func redactBlockedComments(comments []entity.CommentDTO, user entity.User, scope common.SiteScope, guestTokenHash string) {
	for i := range comments {
		redactBlockedComment(&comments[i], user, scope, guestTokenHash)
	}
}
