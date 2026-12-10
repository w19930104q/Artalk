package comments_get

import (
	"fmt"
	"time"

	"github.com/artalkjs/artalk/v2/internal/dao"
	"github.com/artalkjs/artalk/v2/internal/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// HotSortWindow is the rolling period used by the recent-hot ranking.
const HotSortWindow = 7 * 24 * time.Hour

const hotVoteTypeCommentUp = string(entity.VoteTypeCommentUp)

const (
	hotStatsAlias           = "hot_stats"
	hotStatsCommentIDColumn = hotStatsAlias + ".hot_comment_id"
	hotRecentCountColumn    = "COALESCE(" + hotStatsAlias + ".hot_recent_count, 0)"
	hotRecencyWeightColumn  = "COALESCE(" + hotStatsAlias + ".hot_recency_weight, 0)"
	hotLatestVoteColumn     = hotStatsAlias + ".hot_latest_vote_at"
)

// ApplyCommentSort applies the requested ordering to the comment query.
func ApplyCommentSort(query *gorm.DB, d *dao.Dao, scope Scope, sortBy SortRule, now time.Time) *gorm.DB {
	sortBy = NormalizeSortRule(sortBy)
	if sortBy != SortByHot {
		return query.Order(GetSortSQL(scope, sortBy))
	}

	joinSQL, joinArgs := HotSortJoin(
		d.DB().Dialector.Name(),
		d.GetTableName(&entity.Comment{}),
		d.GetTableName(&entity.Vote{}),
		now,
	)
	query = query.Joins(joinSQL, joinArgs...)
	return query.Clauses(clause.OrderBy{Expression: HotOrderExpression(
		d.GetTableName(&entity.Comment{}),
		scope,
	)})
}

// HotSortJoin returns the one aggregate join used by hot sorting. It computes
// recent up-vote count, recency-weighted vote strength, and the latest vote
// time for every comment in a single grouped scan.
func HotSortJoin(dialect, commentTable, voteTable string, now time.Time) (string, []any) {
	since := now.Add(-HotSortWindow)
	sinceArg := hotTimeArgument(dialect, since)
	windowSeconds := int64(HotSortWindow / time.Second)
	elapsed := hotElapsedSecondsExpression(dialect, "hv.created_at")
	recencyWeight := fmt.Sprintf("(%s) / %d.0", elapsed, windowSeconds)

	joinSQL := fmt.Sprintf(`
		LEFT JOIN (
			SELECT
				hv.target_id AS hot_comment_id,
				COUNT(*) AS hot_recent_count,
				COALESCE(SUM(%s), 0) AS hot_recency_weight,
				MAX(hv.created_at) AS hot_latest_vote_at
			FROM %s AS hv
			WHERE hv.type = '%s'
			  AND hv.deleted_at IS NULL
			  AND hv.created_at >= ?
			GROUP BY hv.target_id
		) AS %s ON %s = %s.id`,
		recencyWeight,
		voteTable,
		hotVoteTypeCommentUp,
		hotStatsAlias,
		hotStatsCommentIDColumn,
		commentTable,
	)

	// The recency expression contains its boundary placeholder before the
	// window filter placeholder in the rendered SQL.
	return joinSQL, []any{sinceArg, sinceArg}
}

// HotOrderExpression returns the deterministic ORDER BY expression. Recent
// seven-day up-vote count is primary; recency weight orders equal counts by
// how recently those votes arrived. Unique comment id is the final tie-breaker
// so offset pages cannot drift when scores or timestamps are equal.
func HotOrderExpression(commentTable string, scope Scope) clause.Expr {
	pinnedColumn := "0"
	if scope == ScopePage {
		pinnedColumn = commentTable + ".is_pinned"
	}

	return clause.Expr{SQL: fmt.Sprintf(
		"%s DESC, %s DESC, %s DESC, %s DESC, %s.created_at DESC, %s.id DESC",
		pinnedColumn,
		hotRecentCountColumn,
		hotRecencyWeightColumn,
		hotLatestVoteColumn,
		commentTable,
		commentTable,
	)}
}

func hotTimeArgument(dialect string, t time.Time) any {
	if dialect == "sqlite" {
		// The SQLite driver stores time values as local wall-clock text. Format
		// the boundary in the same representation used by GORM so comparisons
		// and strftime calculations stay on one clock basis.
		return t.Local().Format("2006-01-02 15:04:05.999999999")
	}
	return t
}

func hotElapsedSecondsExpression(dialect, createdColumn string) string {
	switch dialect {
	case "mysql":
		return fmt.Sprintf("TIMESTAMPDIFF(SECOND, ?, %s)", createdColumn)
	case "postgres":
		return fmt.Sprintf("EXTRACT(EPOCH FROM (%s - ?::timestamp))", createdColumn)
	case "sqlserver":
		return fmt.Sprintf("DATEDIFF_BIG(second, ?, %s)", createdColumn)
	default: // SQLite
		return "(CAST(strftime('%s', " + createdColumn + `) AS REAL) - CAST(strftime('%s', ?) AS REAL))`
	}
}
