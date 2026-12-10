package handler_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/artalkjs/artalk/v2/internal/core"
	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/internal/quiethours"
	"github.com/artalkjs/artalk/v2/server/handler"
	"github.com/artalkjs/artalk/v2/server/middleware/limiter"
	"github.com/stretchr/testify/require"
)

func TestCommentCreateQueuesQuietDigestThroughNotifyService(t *testing.T) {
	app, router := NewApiTestApp()
	t.Cleanup(func() { require.NoError(t, app.Cleanup()) })

	app.Conf().Captcha.Enabled = false
	router.Use(limiter.ActionLimitMiddleware(app.App, limiter.ActionLimitConf{}))
	handler.CommentCreate(app.App, router)

	loc := time.FixedZone("CST", 8*60*60)
	now := time.Now().In(loc)
	startClock := now.Add(-30 * time.Minute).Format("15:04")
	endClock := now.Add(2 * time.Hour).Format("15:04")
	window, err := quiethours.AtLocation(now, startClock, endClock, loc)
	require.NoError(t, err)
	require.True(t, window.Active)

	site := app.Dao().FindSite("Site A")
	require.False(t, site.IsEmpty())
	site.QuietHoursEnabled = true
	site.QuietHoursStart = startClock
	site.QuietHoursEnd = endClock
	require.NoError(t, app.Dao().UpdateSite(&site))

	content := "HTTP 端到端免打扰摘要 " + time.Now().Format("20060102150405.000000")
	body := map[string]any{
		"name":      "Quiet HTTP Tester",
		"email":     "quiet-http@example.com",
		"content":   content,
		"page_key":  "/quiet-http-digest",
		"site_name": "Site A",
	}
	data := flowRequest(t, router, "POST", "/comments", body, "", 200)

	var created entity.CommentDTO
	require.NoError(t, json.Unmarshal(data, &created))
	require.NotZero(t, created.ID)
	require.Equal(t, "Site A", created.SiteName)

	var item entity.QuietDigestItem
	require.Eventually(t, func() bool {
		err := app.Dao().DB().Where("comment_id = ?", created.ID).First(&item).Error
		return err == nil
	}, 2*time.Second, 20*time.Millisecond)
	require.Equal(t, entity.QuietDigestStatusPending, item.Status)
	require.Equal(t, site.ID, item.SiteID)
	require.Equal(t, content, app.Dao().FindComment(created.ID).Content)

	notifyService, err := core.AppService[*core.NotifyService](app.App)
	require.NoError(t, err)
	require.NoError(t, notifyService.FlushQuietDigestDueAt(context.Background(), time.Now().Add(24*time.Hour)))

	var saved entity.QuietDigestItem
	require.NoError(t, app.Dao().DB().First(&saved, item.ID).Error)
	require.Equal(t, entity.QuietDigestStatusSent, saved.Status)
	require.NotNil(t, saved.SentAt)
}
