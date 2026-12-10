package notify_pusher_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/artalkjs/artalk/v2/internal/config"
	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/internal/notify_pusher"
	"github.com/artalkjs/artalk/v2/internal/quiethours"
	"github.com/artalkjs/artalk/v2/test"
	"github.com/stretchr/testify/require"
)

type capturedDigestEmail struct {
	Subject string
	Body    string
	To      string
}

func activeWindowClocks(t *testing.T) (string, string, time.Time) {
	t.Helper()
	loc := time.FixedZone("CST", 8*60*60)
	now := time.Now().In(loc)
	start := now.Add(-30 * time.Minute).Format("15:04")
	end := now.Add(2 * time.Hour).Format("15:04")
	window, err := quiethours.AtLocation(now, start, end, loc)
	require.NoError(t, err)
	require.True(t, window.Active, "test schedule must be active at the current wall clock")
	return start, end, window.End
}

func pastWindowClocks() (string, string) {
	loc := time.FixedZone("CST", 8*60*60)
	now := time.Now().In(loc)
	return now.Add(-2 * time.Hour).Format("15:04"), now.Add(-time.Hour).Format("15:04")
}

func TestQuietHoursDefersAndFlushesSiteDigest(t *testing.T) {
	app, err := test.NewTestApp()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, app.Cleanup()) })
	d := app.Dao()

	startClock, endClock, _ := activeWindowClocks(t)
	siteA := d.FindSite("Site A")
	require.False(t, siteA.IsEmpty())
	siteA.QuietHoursEnabled = true
	siteA.QuietHoursStart = startClock
	siteA.QuietHoursEnd = endClock
	require.NoError(t, d.UpdateSite(&siteA))

	siteB := entity.Site{
		Name:              "Quiet Digest Site B",
		Urls:              "https://b.example.org",
		QuietHoursEnabled: true,
		QuietHoursStart:   startClock,
		QuietHoursEnd:     endClock,
	}
	require.NoError(t, d.CreateSite(&siteB))

	var immediateCalls int32
	var digestMu sync.Mutex
	var digestEmails []capturedDigestEmail
	pusher := notify_pusher.NewNotifyPusher(&notify_pusher.NotifyPusherConf{
		AdminNotifyConf: config.AdminNotifyConf{
			Email: &config.AdminEmailConf{Enabled: true},
		},
		Dao:      d,
		TimeZone: "Asia/Shanghai",
		EmailPush: func(*entity.Notify) error {
			atomic.AddInt32(&immediateCalls, 1)
			return nil
		},
		DigestEmailPush: func(subject, body, to string) {
			digestMu.Lock()
			defer digestMu.Unlock()
			digestEmails = append(digestEmails, capturedDigestEmail{Subject: subject, Body: body, To: to})
		},
	})

	comments := []entity.Comment{
		{Content: "<p>夜间摘要 Alpha 第一条</p>", UserID: 1001, SiteName: "Site A", PageKey: "/quiet-digest"},
		{Content: "夜间摘要 Beta 第二条", UserID: 1001, SiteName: "Site A", PageKey: "/quiet-digest"},
		{Content: "夜间摘要 Gamma 第三条", UserID: 1001, SiteName: "Site A", PageKey: "/quiet-digest"},
		{Content: "Site B 的夜间摘要 Delta", UserID: 1001, SiteName: "Quiet Digest Site B", PageKey: "/quiet-digest-b"},
	}
	for i := range comments {
		require.NoError(t, d.CreateComment(&comments[i]))
		pusher.Push(&comments[i], nil)
	}

	require.EqualValues(t, 0, atomic.LoadInt32(&immediateCalls), "quiet comments must not send immediate notifications")
	digestMu.Lock()
	require.Empty(t, digestEmails)
	digestMu.Unlock()

	var queued []entity.QuietDigestItem
	require.NoError(t, d.DB().Where("status = ?", entity.QuietDigestStatusPending).Find(&queued).Error)
	require.Len(t, queued, len(comments))

	var deferredNotifies int64
	require.NoError(t, d.DB().Model(&entity.Notify{}).Where("comment_id IN ?", []uint{
		comments[0].ID, comments[1].ID, comments[2].ID, comments[3].ID,
	}).Count(&deferredNotifies).Error)
	require.Zero(t, deferredNotifies)

	// A second push for the same comment is idempotent and does not fan out.
	pusher.Push(&comments[0], nil)
	require.EqualValues(t, 0, atomic.LoadInt32(&immediateCalls))

	flushAt := time.Now().Add(24 * time.Hour)
	require.NoError(t, pusher.FlushQuietDigestDueAt(context.Background(), flushAt))

	var sentItems int64
	require.NoError(t, d.DB().Model(&entity.QuietDigestItem{}).Where("status = ?", entity.QuietDigestStatusSent).Count(&sentItems).Error)
	require.EqualValues(t, len(comments), sentItems)

	admins := d.GetAllAdmins()
	expectedRecipients := 0
	for _, admin := range admins {
		if admin.ReceiveEmail {
			expectedRecipients++
		}
	}
	digestMu.Lock()
	defer digestMu.Unlock()
	require.Len(t, digestEmails, expectedRecipients)

	for _, email := range digestEmails {
		require.Contains(t, email.Subject, "免打扰汇总")
		require.Contains(t, email.Body, "Site A")
		require.Contains(t, email.Body, "Quiet Digest Site B")
		require.Contains(t, email.Body, "(3)")
		require.Contains(t, email.Body, "(1)")
		require.Contains(t, email.Body, "夜间摘要 Alpha 第一条")
		require.Contains(t, email.Body, "夜间摘要 Beta 第二条")
		require.Contains(t, email.Body, "夜间摘要 Gamma 第三条")
		require.Contains(t, email.Body, "Site B 的夜间摘要 Delta")
		require.Contains(t, email.Body, "查看评论")
	}

	// A later flush has no due rows and must not send a second digest.
	require.NoError(t, pusher.FlushQuietDigestDueAt(context.Background(), flushAt.Add(time.Hour)))
	require.Len(t, digestEmails, expectedRecipients)
}

func TestQuietHoursOutsideWindowSendsImmediately(t *testing.T) {
	app, err := test.NewTestApp()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, app.Cleanup()) })
	d := app.Dao()

	startClock, endClock := pastWindowClocks()
	site := entity.Site{
		Name:              "Immediate Quiet Site",
		Urls:              "https://immediate.example.org",
		QuietHoursEnabled: true,
		QuietHoursStart:   startClock,
		QuietHoursEnd:     endClock,
	}
	require.NoError(t, d.CreateSite(&site))

	var immediateCalls int32
	pusher := notify_pusher.NewNotifyPusher(&notify_pusher.NotifyPusherConf{
		AdminNotifyConf: config.AdminNotifyConf{Email: &config.AdminEmailConf{Enabled: true}},
		Dao:             d,
		EmailPush: func(notify *entity.Notify) error {
			atomic.AddInt32(&immediateCalls, 1)
			require.NotZero(t, notify.ID)
			return nil
		},
		DigestEmailPush: func(string, string, string) {
			t.Fatal("digest email must not be used outside the quiet window")
		},
	})

	comment := entity.Comment{Content: "Outside quiet hours should notify now", UserID: 1001, SiteName: site.Name, PageKey: "/immediate"}
	require.NoError(t, d.CreateComment(&comment))
	pusher.Push(&comment, nil)

	require.EqualValues(t, len(d.GetAllAdmins()), atomic.LoadInt32(&immediateCalls))
	var queued int64
	require.NoError(t, d.DB().Model(&entity.QuietDigestItem{}).Where("comment_id = ?", comment.ID).Count(&queued).Error)
	require.Zero(t, queued)
}

func TestQuietDigestSchedulerFlushesDueRowsAfterRestart(t *testing.T) {
	app, err := test.NewTestApp()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, app.Cleanup()) })
	d := app.Dao()

	comment := entity.Comment{Content: "Durable digest after restart", UserID: 1001, SiteName: "Site A", PageKey: "/durable-digest"}
	require.NoError(t, d.CreateComment(&comment))
	item := &entity.QuietDigestItem{
		SiteID:      1000,
		SiteName:    "Site A",
		WindowStart: time.Now().Add(-2 * time.Hour),
		WindowEnd:   time.Now().Add(-time.Minute),
		CommentID:   comment.ID,
		Status:      entity.QuietDigestStatusPending,
	}
	require.NoError(t, d.CreateQuietDigestItem(item))

	reports := make(chan notify_pusher.QuietDigestReport, 1)
	scheduler := notify_pusher.NewQuietDigestScheduler(
		d,
		func(_ context.Context, report notify_pusher.QuietDigestReport) error {
			reports <- report
			return nil
		},
		nil,
	)
	scheduler.Start()
	defer scheduler.Close()

	select {
	case report := <-reports:
		require.EqualValues(t, 1, report.TotalCount)
		require.Len(t, report.Sites, 1)
		require.Equal(t, "Site A", report.Sites[0].SiteName)
		require.Contains(t, report.Sites[0].Previews[0].Summary, "Durable digest after restart")
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler did not flush a due digest on startup")
	}

	require.Eventually(t, func() bool {
		var saved entity.QuietDigestItem
		require.NoError(t, d.DB().First(&saved, item.ID).Error)
		return saved.Status == entity.QuietDigestStatusSent && saved.SentAt != nil
	}, time.Second, 10*time.Millisecond)
}
