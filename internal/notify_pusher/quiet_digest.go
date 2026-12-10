package notify_pusher

import (
	"context"
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/artalkjs/artalk/v2/internal/dao"
	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/internal/log"
	"github.com/artalkjs/artalk/v2/internal/utils"
)

const (
	// QuietDigestPreviewLimit is the number of comment excerpts shown per site.
	QuietDigestPreviewLimit = 5
	// QuietDigestSummaryRunes limits each excerpt in the digest email/push.
	QuietDigestSummaryRunes = 120
	// DefaultQuietDigestTick is short enough to satisfy delivery within one minute.
	DefaultQuietDigestTick = 10 * time.Second
)

var htmlTagPattern = regexp.MustCompile(`(?is)<[^>]*>`)

// QuietDigestPreview is one representative comment in a site section.
type QuietDigestPreview struct {
	CommentID  uint      `json:"comment_id"`
	Nick       string    `json:"nick"`
	Summary    string    `json:"summary"`
	PageTitle  string    `json:"page_title"`
	PageURL    string    `json:"page_url"`
	CommentURL string    `json:"comment_url"`
	CreatedAt  time.Time `json:"created_at"`
}

// QuietDigestSiteReport groups deferred comments for one site/window.
type QuietDigestSiteReport struct {
	SiteID      uint                 `json:"site_id"`
	SiteName    string               `json:"site_name"`
	WindowStart time.Time            `json:"window_start"`
	WindowEnd   time.Time            `json:"window_end"`
	Count       int                  `json:"count"`
	Previews    []QuietDigestPreview `json:"previews"`
}

// QuietDigestReport is the one aggregate notification for a due scheduler run.
type QuietDigestReport struct {
	GeneratedAt time.Time               `json:"generated_at"`
	TotalCount  int                     `json:"total_count"`
	Sites       []QuietDigestSiteReport `json:"sites"`
}

type quietDigestGroupKey struct {
	SiteID    uint
	WindowEnd int64
}

// BuildQuietDigestReport loads comments for durable queue rows and groups them
// by site and quiet-window end.
func BuildQuietDigestReport(d *dao.Dao, items []entity.QuietDigestItem, now time.Time) QuietDigestReport {
	report := QuietDigestReport{GeneratedAt: now}
	groups := make(map[quietDigestGroupKey]*QuietDigestSiteReport)
	order := make([]quietDigestGroupKey, 0)

	for _, item := range items {
		key := quietDigestGroupKey{SiteID: item.SiteID, WindowEnd: item.WindowEnd.UnixNano()}
		group, ok := groups[key]
		if !ok {
			group = &QuietDigestSiteReport{
				SiteID:      item.SiteID,
				SiteName:    item.SiteName,
				WindowStart: item.WindowStart,
				WindowEnd:   item.WindowEnd,
				Previews:    []QuietDigestPreview{},
			}
			groups[key] = group
			order = append(order, key)
		}
		group.Count++
		report.TotalCount++

		if len(group.Previews) >= QuietDigestPreviewLimit {
			continue
		}

		comment := d.FindComment(item.CommentID)
		if comment.IsEmpty() {
			continue
		}
		user := d.FetchUserForComment(&comment)
		page := d.FetchPageForComment(&comment)
		commentURL := d.GetLinkToReplyByComment(&comment)

		group.Previews = append(group.Previews, QuietDigestPreview{
			CommentID:  comment.ID,
			Nick:       user.Name,
			Summary:    DigestPlainSummary(comment.Content),
			PageTitle:  page.Title,
			PageURL:    d.GetPageAccessibleURL(&page),
			CommentURL: commentURL,
			CreatedAt:  comment.CreatedAt,
		})
	}

	report.Sites = make([]QuietDigestSiteReport, 0, len(order))
	for _, key := range order {
		report.Sites = append(report.Sites, *groups[key])
	}
	sort.SliceStable(report.Sites, func(i, j int) bool {
		if report.Sites[i].SiteName != report.Sites[j].SiteName {
			return report.Sites[i].SiteName < report.Sites[j].SiteName
		}
		return report.Sites[i].WindowEnd.Before(report.Sites[j].WindowEnd)
	})
	return report
}

// DigestPlainSummary converts stored Markdown/HTML comment content into a
// short plain-text excerpt suitable for email and push notifications.
func DigestPlainSummary(content string) string {
	rendered, err := utils.Marked(content)
	if err != nil || rendered == "" {
		rendered = content
	}
	text := htmlTagPattern.ReplaceAllString(rendered, "")
	text = html.UnescapeString(text)
	text = strings.Join(strings.Fields(text), " ")
	text = strings.TrimSpace(text)
	if text == "" {
		text = strings.Join(strings.Fields(content), " ")
	}

	runes := []rune(text)
	if len(runes) > QuietDigestSummaryRunes {
		text = strings.TrimSpace(string(runes[:QuietDigestSummaryRunes])) + "…"
	}
	return text
}

// RenderQuietDigest creates the subject, plain-text body and HTML email body.
func RenderQuietDigest(report QuietDigestReport) (subject string, textBody string, htmlBody string) {
	subject = digestSubject(report)
	textBody = renderDigestText(report)
	htmlBody = renderDigestHTML(report)
	return subject, textBody, htmlBody
}

func digestSubject(report QuietDigestReport) string {
	if len(report.Sites) == 1 {
		site := report.Sites[0]
		return "Artalk 免打扰汇总 / Quiet Hours Digest · " + site.SiteName + " · " +
			itoa(site.Count) + " 条新评论"
	}
	return "Artalk 免打扰汇总 / Quiet Hours Digest · " +
		itoa(report.TotalCount) + " 条新评论，" + itoa(len(report.Sites)) + " 个站点"
}

func renderDigestText(report QuietDigestReport) string {
	var b strings.Builder
	b.WriteString("Artalk 免打扰评论汇总 / Artalk Quiet Hours Comment Digest\n")
	b.WriteString("生成时间 / Generated: " + report.GeneratedAt.Format("2006-01-02 15:04:05 MST") + "\n")
	b.WriteString("评论总数 / Total comments: " + itoa(report.TotalCount) + "\n\n")

	for _, site := range report.Sites {
		b.WriteString("站点 / Site: " + site.SiteName + "\n")
		b.WriteString("免打扰时段 / Quiet window: " +
			site.WindowStart.Format("2006-01-02 15:04") + " - " +
			site.WindowEnd.Format("2006-01-02 15:04") + "\n")
		b.WriteString("条数 / Count: " + itoa(site.Count) + "\n")
		b.WriteString("前几条摘要 / Recent excerpts:\n")
		for i, preview := range site.Previews {
			nick := strings.TrimSpace(preview.Nick)
			if nick == "" {
				nick = "Anonymous"
			}
			b.WriteString("  " + itoa(i+1) + ". [" + nick + "] " + preview.Summary + "\n")
			if preview.PageTitle != "" {
				b.WriteString("     页面 / Page: " + preview.PageTitle + "\n")
			}
			if preview.CommentURL != "" {
				b.WriteString("     链接 / Link: " + preview.CommentURL + "\n")
			}
		}
		if site.Count > len(site.Previews) {
			b.WriteString("  …另有 " + itoa(site.Count-len(site.Previews)) + " 条评论未在摘要中展开。\n")
		}
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

func renderDigestHTML(report QuietDigestReport) string {
	var b strings.Builder
	b.WriteString(`<div style="max-width:760px;margin:0 auto;padding:24px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Arial,'PingFang SC','Microsoft YaHei',sans-serif;color:#1f2933;line-height:1.6;">`)
	b.WriteString(`<h2 style="margin:0 0 8px;">Artalk 免打扰评论汇总</h2>`)
	b.WriteString(`<p style="margin:0 0 20px;color:#52606d;">Quiet hours digest · Generated ` +
		html.EscapeString(report.GeneratedAt.Format("2006-01-02 15:04:05 MST")) +
		` · Total ` + itoa(report.TotalCount) + ` comments</p>`)

	for _, site := range report.Sites {
		b.WriteString(`<section style="border:1px solid #e4e7eb;border-radius:8px;padding:16px 20px;margin:0 0 18px;">`)
		b.WriteString(`<h3 style="margin:0 0 4px;font-size:18px;">` + html.EscapeString(site.SiteName) +
			` <span style="color:#7b8794;font-weight:400;">(` + itoa(site.Count) + `)</span></h3>`)
		b.WriteString(`<p style="margin:0 0 12px;color:#7b8794;font-size:13px;">Window ` +
			html.EscapeString(site.WindowStart.Format("2006-01-02 15:04")) + ` – ` +
			html.EscapeString(site.WindowEnd.Format("2006-01-02 15:04")) + `</p>`)
		b.WriteString(`<ol style="margin:0;padding-left:20px;">`)
		for _, preview := range site.Previews {
			nick := strings.TrimSpace(preview.Nick)
			if nick == "" {
				nick = "Anonymous"
			}
			b.WriteString(`<li style="margin-bottom:10px;">`)
			b.WriteString(`<strong>` + html.EscapeString(nick) + `：</strong>`)
			b.WriteString(html.EscapeString(preview.Summary))
			if preview.CommentURL != "" {
				b.WriteString(` <a href="` + html.EscapeString(preview.CommentURL) +
					`" style="color:#2563eb;text-decoration:none;">查看评论</a>`)
			}
			if preview.PageTitle != "" {
				b.WriteString(`<div style="color:#7b8794;font-size:12px;">Page: ` +
					html.EscapeString(preview.PageTitle) + `</div>`)
			}
			b.WriteString(`</li>`)
		}
		b.WriteString(`</ol>`)
		if site.Count > len(site.Previews) {
			b.WriteString(`<p style="margin:8px 0 0;color:#7b8794;font-size:13px;">另有 ` +
				itoa(site.Count-len(site.Previews)) + ` 条评论未展开。</p>`)
		}
		b.WriteString(`</section>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

func itoa(value int) string {
	return strconv.Itoa(value)
}

// QuietDigestDispatcher sends one rendered digest for a due batch.
type QuietDigestDispatcher func(context.Context, QuietDigestReport) error

// QuietDigestScheduler periodically flushes durable due digest rows.
type QuietDigestScheduler struct {
	dao      *dao.Dao
	dispatch QuietDigestDispatcher
	now      func() time.Time
	interval time.Duration

	mu     sync.Mutex
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewQuietDigestScheduler creates a scheduler. Tests may call FlushDueAt
// directly with a controlled time instead of waiting for the ticker.
func NewQuietDigestScheduler(d *dao.Dao, dispatch QuietDigestDispatcher, now func() time.Time) *QuietDigestScheduler {
	if now == nil {
		now = time.Now
	}
	return &QuietDigestScheduler{
		dao:      d,
		dispatch: dispatch,
		now:      now,
		interval: DefaultQuietDigestTick,
	}
}

// Start launches the periodic worker. It is safe to call once per scheduler.
func (s *QuietDigestScheduler) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.wg.Add(1)
	go s.run(ctx)
}

// Close stops the worker and waits for an in-flight flush to finish.
func (s *QuietDigestScheduler) Close() {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		s.wg.Wait()
	}
}

func (s *QuietDigestScheduler) run(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	s.flushAsync(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.flushAsync(ctx)
		}
	}
}

func (s *QuietDigestScheduler) flushAsync(ctx context.Context) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if err := s.FlushDue(ctx); err != nil {
			log.Error("[QuietDigest] flush failed: ", err)
		}
	}()
}

// FlushDue flushes rows due at the scheduler clock.
func (s *QuietDigestScheduler) FlushDue(ctx context.Context) error {
	return s.FlushDueAt(ctx, s.now())
}

// FlushDueAt loads and dispatches all rows whose window ended by now.
func (s *QuietDigestScheduler) FlushDueAt(ctx context.Context, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Load every due row so one window produces exactly one aggregate digest.
	items, err := s.dao.FindDueQuietDigestItems(now, 0)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}

	report := BuildQuietDigestReport(s.dao, items, now)
	if s.dispatch != nil {
		if err := s.dispatch(ctx, report); err != nil {
			ids := make([]uint, 0, len(items))
			for _, item := range items {
				ids = append(ids, item.ID)
			}
			_ = s.dao.RecordQuietDigestDispatchFailure(ids, err)
			return err
		}
	}

	ids := make([]uint, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return s.dao.MarkQuietDigestItemsSent(ids, now)
}
