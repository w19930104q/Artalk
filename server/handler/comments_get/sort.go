package comments_get

import "strings"

type SortRule string

const (
	SortByDateDesc SortRule = "date_desc"
	SortByDateAsc  SortRule = "date_asc"
	SortByVote     SortRule = "vote"
	SortByHot      SortRule = "hot"
)

// NormalizeSortRule accepts public sort aliases while keeping unknown values
// on the existing default path.
func NormalizeSortRule(rule SortRule) SortRule {
	switch strings.ToLower(strings.TrimSpace(string(rule))) {
	case string(SortByHot), "hot_desc", "recent_hot", "recently_hot", "trending":
		return SortByHot
	case "best", "hottest":
		return SortByVote
	default:
		return rule
	}
}

// Get sort rule for orders that do not need database-specific score building.
// The final id key makes offset pages deterministic when timestamp or vote
// values are equal.
func GetSortSQL(scope Scope, sortBy SortRule) string {
	switch NormalizeSortRule(sortBy) {
	case SortByDateDesc:
		return "created_at DESC, id DESC"
	case SortByDateAsc:
		return "created_at ASC, id ASC"
	case SortByVote:
		return "vote_up DESC, created_at DESC, id DESC"
	case SortByHot:
		// Hot ordering is built by ApplyCommentSort so the seven-day window and
		// recency expression use the active database dialect.
		return "is_pinned DESC, created_at DESC, id DESC"
	}

	if scope == ScopePage {
		return "is_pinned DESC, created_at DESC, id DESC"
	}

	return "created_at DESC, id DESC"
}
