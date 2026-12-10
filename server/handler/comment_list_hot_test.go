package handler_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/server/handler"
	"github.com/stretchr/testify/require"
)

func TestCommentListHotSortHTTP(t *testing.T) {
	app, router := NewApiTestApp()
	t.Cleanup(func() { require.NoError(t, app.Cleanup()) })
	handler.CommentList(app.App, router)

	const pageKey = "/hot-http-test"
	page := app.Dao().NewPage(pageKey, "Hot HTTP", "Site A")
	require.NotZero(t, page.ID)
	now := time.Now()
	specs := []struct {
		pinned  bool
		upvotes int
		voteAge time.Duration
	}{
		{pinned: true},
		{upvotes: 4, voteAge: 6 * 24 * time.Hour},
		{upvotes: 3, voteAge: time.Hour},
		{upvotes: 1, voteAge: time.Minute},
	}
	comments := make([]entity.Comment, 0, len(specs))
	for i, spec := range specs {
		c := entity.Comment{Content: fmt.Sprintf("http-hot-%d", i), PageKey: pageKey, SiteName: "Site A", UserID: 1001}
		c.CreatedAt = now.Add(-time.Duration(i+1) * 24 * time.Hour)
		c.IsPinned = spec.pinned
		comments = append(comments, c)
	}
	require.NoError(t, app.Dao().DB().Create(&comments).Error)
	var votes []entity.Vote
	for i, spec := range specs {
		for range spec.upvotes {
			votes = append(votes, entity.Vote{TargetID: comments[i].ID, Type: entity.VoteTypeCommentUp, UserID: 1001, CreatedAt: now.Add(-spec.voteAge)})
		}
	}
	require.NoError(t, app.Dao().DB().Create(&votes).Error)

	body := flowRequest(t, router, http.MethodGet, "/comments?page_key="+pageKey+"&site_name=Site%20A&flat_mode=true&limit=10&sort_by=hot", nil, "", http.StatusOK)
	var resp handler.ResponseCommentList
	require.NoError(t, json.Unmarshal(body, &resp))
	require.EqualValues(t, len(specs), resp.Count)
	require.Len(t, resp.Comments, len(specs))
	require.Equal(t, comments[0].ID, resp.Comments[0].ID)
	require.Equal(t, comments[1].ID, resp.Comments[1].ID)
	require.Equal(t, comments[2].ID, resp.Comments[2].ID)
	require.Equal(t, comments[3].ID, resp.Comments[3].ID)
}
