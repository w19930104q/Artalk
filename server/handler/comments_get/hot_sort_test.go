package comments_get

import (
	"fmt"
	"testing"
	"time"

	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/test"
	"github.com/stretchr/testify/require"
)

type hotSortFixtureCase struct {
	name       string
	pinned     bool
	commentAge time.Duration
	upvotes    int
	voteAge    time.Duration
}

func TestNormalizeHotSortRule(t *testing.T) {
	require.Equal(t, SortByHot, NormalizeSortRule(SortRule("hot")))
	require.Equal(t, SortByHot, NormalizeSortRule(SortRule("HOT_DESC")))
	require.Equal(t, SortByHot, NormalizeSortRule(SortRule("recent_hot")))
	require.Equal(t, SortByVote, NormalizeSortRule(SortRule("vote")))
	require.Equal(t, SortRule("unknown"), NormalizeSortRule(SortRule("unknown")))
}

func TestHotSortOrdersRecentVotesAndKeepsPinnedFirst(t *testing.T) {
	app, err := test.NewTestApp()
	require.NoError(t, err)
	defer func() { require.NoError(t, app.Cleanup()) }()

	const pageKey = "/hot-sort-order-test"
	page := app.Dao().NewPage(pageKey, "Hot sort order", "Site A")
	require.NotZero(t, page.ID)

	now := time.Now()
	cases := []hotSortFixtureCase{
		{name: "pinned without recent votes", pinned: true, commentAge: 30 * 24 * time.Hour},
		{name: "four votes six days old", commentAge: 10 * 24 * time.Hour, upvotes: 4, voteAge: 6 * 24 * time.Hour},
		{name: "three votes one hour old", commentAge: 9 * 24 * time.Hour, upvotes: 3, voteAge: time.Hour},
		{name: "two votes one minute old", commentAge: 8 * 24 * time.Hour, upvotes: 2, voteAge: time.Minute},
		{name: "two votes six days old", commentAge: 8 * 24 * time.Hour, upvotes: 2, voteAge: 6 * 24 * time.Hour},
		{name: "one vote one second old", commentAge: 7 * 24 * time.Hour, upvotes: 1, voteAge: time.Second},
		{name: "two votes outside seven days", commentAge: 6 * 24 * time.Hour, upvotes: 2, voteAge: 8 * 24 * time.Hour},
		{name: "recent comment without votes", commentAge: time.Hour},
	}

	comments := make([]entity.Comment, 0, len(cases))
	for i, tc := range cases {
		comment := entity.Comment{
			Content:  fmt.Sprintf("hot-order-%d", i),
			PageKey:  pageKey,
			SiteName: "Site A",
			UserID:   1001,
			Rid:      0,
			RootID:   0,
			IsPinned: tc.pinned,
		}
		comment.CreatedAt = now.Add(-tc.commentAge)
		comments = append(comments, comment)
	}
	require.NoError(t, app.Dao().DB().Create(&comments).Error)

	var votes []entity.Vote
	for i, tc := range cases {
		for range tc.upvotes {
			votes = append(votes, entity.Vote{
				TargetID:  comments[i].ID,
				Type:      entity.VoteTypeCommentUp,
				UserID:    1001,
				CreatedAt: now.Add(-tc.voteAge),
			})
		}
	}
	require.NoError(t, app.Dao().DB().CreateInBatches(&votes, 50).Error)

	opts := QueryOptions{
		Scope: ScopePage,
		PagePayload: PageScopePayload{
			SiteName: "Site A",
			PageKey:  pageKey,
		},
		SortBy: SortByHot,
	}
	got, count, rootsCount := FindComments(app.Dao(), opts, FindOptions{Limit: 100, Nested: false})
	require.EqualValues(t, len(cases), count)
	require.EqualValues(t, len(cases), rootsCount)
	require.Len(t, got, len(cases))

	wantNames := []string{
		"pinned without recent votes",
		"four votes six days old",
		"three votes one hour old",
		"two votes one minute old",
		"two votes six days old",
		"one vote one second old",
		"recent comment without votes",
		"two votes outside seven days",
	}
	gotNames := make([]string, 0, len(wantNames))
	for _, dto := range got {
		for i, comment := range comments {
			if comment.ID == dto.ID {
				gotNames = append(gotNames, cases[i].name)
				break
			}
		}
	}
	require.Equal(t, wantNames, gotNames)
	require.True(t, got[0].IsPinned)
}

func TestHotSortPaginationTraversesAllTwoThousandCommentsExactlyOnce(t *testing.T) {
	app, err := test.NewTestApp()
	require.NoError(t, err)
	defer func() { require.NoError(t, app.Cleanup()) }()

	const total = 2000
	const pageSize = 50
	const pageKey = "/hot-sort-pagination-2000"
	page := app.Dao().NewPage(pageKey, "Hot pagination 2000", "Site A")
	require.NotZero(t, page.ID)

	now := time.Now()
	comments := make([]entity.Comment, total)
	for i := range comments {
		comment := entity.Comment{
			Content:  fmt.Sprintf("hot-pagination-%04d", i),
			PageKey:  pageKey,
			SiteName: "Site A",
			UserID:   1001,
			Rid:      0,
			RootID:   0,
		}
		comment.CreatedAt = now.Add(-time.Duration(i) * time.Minute)
		comments[i] = comment
	}
	require.NoError(t, app.Dao().DB().CreateInBatches(&comments, 100).Error)

	votes := make([]entity.Vote, 0, total)
	for i := range comments {
		votes = append(votes, entity.Vote{
			TargetID:  comments[i].ID,
			Type:      entity.VoteTypeCommentUp,
			UserID:    1001,
			CreatedAt: now.Add(-time.Duration(i%7) * 24 * time.Hour),
		})
	}
	require.NoError(t, app.Dao().DB().CreateInBatches(&votes, 200).Error)

	opts := QueryOptions{
		Scope: ScopePage,
		PagePayload: PageScopePayload{
			SiteName: "Site A",
			PageKey:  pageKey,
		},
		SortBy: SortByHot,
	}

	seen := make(map[uint]struct{}, total)
	pagedIDs := make([]uint, 0, total)
	for offset := 0; offset < total; offset += pageSize {
		got, count, rootsCount := FindComments(app.Dao(), opts, FindOptions{
			Offset: offset,
			Limit:  pageSize,
			Nested: false,
		})
		require.EqualValues(t, total, count)
		require.EqualValues(t, total, rootsCount)
		require.Len(t, got, pageSize)

		for _, dto := range got {
			require.True(t, dto.Visible)
			_, duplicate := seen[dto.ID]
			require.Falsef(t, duplicate, "comment %d repeated at offset %d", dto.ID, offset)
			seen[dto.ID] = struct{}{}
			pagedIDs = append(pagedIDs, dto.ID)
		}
	}
	require.Len(t, seen, total)

	all, count, rootsCount := FindComments(app.Dao(), opts, FindOptions{Limit: total, Nested: false})
	require.EqualValues(t, total, count)
	require.EqualValues(t, total, rootsCount)
	require.Len(t, all, total)
	allIDs := make([]uint, 0, total)
	for _, dto := range all {
		allIDs = append(allIDs, dto.ID)
	}
	require.Equal(t, allIDs, pagedIDs, "offset pages must concatenate to the same deterministic hot order")
}
