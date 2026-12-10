package notify_pusher

import (
	"context"
	"html"
	"strings"
	"time"

	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/internal/log"
	"github.com/artalkjs/artalk/v2/internal/notify_pusher/sender"
	"github.com/artalkjs/artalk/v2/internal/quiethours"
)

// deferToQuietDigest intercepts a comment when its site has an active quiet
// window. It returns true when the normal immediate notification fan-out must
// be skipped because the comment was durably queued for the digest.
func (pusher *NotifyPusher) deferToQuietDigest(comment *entity.Comment, pComment *entity.Comment) bool {
	site := pusher.dao.FindSite(comment.SiteName)
	if site.IsEmpty() || !site.QuietHoursEnabled {
		return false
	}

	loc := pusher.quietLocation(site)
	startClock := strings.TrimSpace(site.QuietHoursStart)
	endClock := strings.TrimSpace(site.QuietHoursEnd)
	if startClock == "" {
		startClock = quiethours.DefaultStart
	}
	if endClock == "" {
		endClock = quiethours.DefaultEnd
	}
	window, err := quiethours.AtLocation(pusher.now().In(loc), startClock, endClock, loc)
	if err != nil {
		log.Error("[QuietDigest] invalid schedule for site ", site.Name, ": ", err)
		return false
	}
	if !window.Active {
		return false
	}
	if !pusher.hasDeferrableNotification(comment, pComment) {
		return false
	}

	item := &entity.QuietDigestItem{
		SiteID:      site.ID,
		SiteName:    site.Name,
		WindowStart: window.Start,
		WindowEnd:   window.End,
		CommentID:   comment.ID,
		Status:      entity.QuietDigestStatusPending,
	}
	if err := pusher.dao.CreateQuietDigestItem(item); err != nil {
		log.Error("[QuietDigest] queue comment failed: ", err)
		// Fail open: preserve the existing immediate notification path rather
		// than losing a comment notification because the queue write failed.
		return false
	}

	log.Debug("[QuietDigest] comment ", comment.ID, " deferred for site ", site.Name,
		" until ", window.End.Format(time.RFC3339))
	return true
}

func (pusher *NotifyPusher) quietLocation(site entity.Site) *time.Location {
	for _, timezone := range []string{site.QuietHoursTimezone, pusher.conf.TimeZone} {
		if timezone == "" {
			continue
		}
		if loc, err := time.LoadLocation(timezone); err == nil {
			return loc
		}
		log.Warn("[QuietDigest] invalid timezone ", timezone, ", falling back to process timezone")
	}
	return time.Local
}

// hasDeferrableNotification applies the same audience/moderation rules as the
// immediate path so quiet hours do not queue comments that would be suppressed
// by recipient preferences or moderation settings.
func (pusher *NotifyPusher) hasDeferrableNotification(comment *entity.Comment, pComment *entity.Comment) bool {
	isRootComment := pComment == nil || pComment.IsEmpty()

	if !isRootComment && pusher.checkNeedSendEmailToUser(comment, pComment) {
		return true
	}

	if isRootComment || pusher.conf.NoiseMode {
		for _, admin := range pusher.dao.GetAllAdmins() {
			if pusher.checkNeedSendEmailToAdmin(comment, pComment, &admin) {
				return true
			}
		}
	}

	return pusher.checkNeedMultiPush(comment, pComment)
}

// dispatchQuietDigest sends one aggregate digest through the configured admin
// email and multi-push channels.
func (pusher *NotifyPusher) dispatchQuietDigest(_ context.Context, report QuietDigestReport) error {
	subject, textBody, htmlBody := RenderQuietDigest(report)
	pusher.sendQuietDigestEmails(subject, htmlBody)
	return pusher.sendQuietDigestMulti(subject, textBody, report)
}

func (pusher *NotifyPusher) sendQuietDigestEmails(subject, htmlBody string) {
	if pusher.conf.Email == nil || !pusher.conf.Email.Enabled || pusher.conf.DigestEmailPush == nil {
		return
	}

	sentTo := map[string]struct{}{}
	for _, admin := range pusher.dao.GetAllAdmins() {
		if !admin.ReceiveEmail {
			continue
		}
		if _, exists := sentTo[admin.Email]; exists {
			continue
		}
		sentTo[admin.Email] = struct{}{}
		pusher.conf.DigestEmailPush(subject, htmlBody, admin.Email)
	}
}

func (pusher *NotifyPusher) sendQuietDigestMulti(subject, textBody string, report QuietDigestReport) error {
	if len(pusher.dao.GetAllAdminIDs()) == 0 {
		log.Warn("Quiet digest multi-push skipped: no admin user found")
	}

	// Built-in notify services (Telegram, DingTalk, Slack and LINE).
	if err := pusher.helper.Send(pusher.ctx, subject, html.EscapeString(textBody)); err != nil {
		log.Error("[QuietDigest][Notify] ", err)
		return err
	}

	if pusher.conf.Lark.Enabled {
		sender.SendLark(pusher.conf.Lark.WebhookURL, subject, textBody, pusher.conf.Lark.MsgType == "card")
	}
	if pusher.conf.Bark.Enabled {
		sender.SendBark(pusher.conf.Bark.Server, subject, textBody)
	}
	if pusher.conf.WebHook.Enabled {
		sender.SendWebHook(pusher.conf.WebHook.URL, &sender.NotifyWebHookReqBody{
			NotifySubject: subject,
			NotifyBody:    textBody,
			Digest:        report,
		})
	}
	return nil
}
