package notify_pusher

import (
	"context"
	"time"

	"github.com/artalkjs/artalk/v2/internal/config"
	"github.com/artalkjs/artalk/v2/internal/dao"
	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/internal/log"
	"github.com/nikoksr/notify"
	"github.com/nikoksr/notify/service/dingding"
	"github.com/nikoksr/notify/service/line"
	"github.com/nikoksr/notify/service/slack"
	"github.com/nikoksr/notify/service/telegram"
)

type NotifyPusherConf struct {
	config.AdminNotifyConf
	Dao *dao.Dao

	// Provide a custom function to bridge the gap between Notify pusher and Email pusher
	EmailPush func(notify *entity.Notify) error

	// DigestEmailPush sends one aggregate quiet-hours digest email to an admin.
	DigestEmailPush func(subject, htmlBody, toAddr string)

	// TimeZone is used for site quiet-hours clock calculations.
	TimeZone string
}

type NotifyPusher struct {
	conf   *NotifyPusherConf
	dao    *dao.Dao
	ctx    context.Context
	helper *notify.Notify
	now    func() time.Time
	digest *QuietDigestScheduler
}

func NewNotifyPusher(conf *NotifyPusherConf) *NotifyPusher {
	pusher := &NotifyPusher{
		conf:   conf,
		dao:    conf.Dao,
		ctx:    context.Background(),
		helper: notify.New(),
		now:    time.Now,
	}

	pusher.loadHelper()
	pusher.digest = NewQuietDigestScheduler(pusher.dao, pusher.dispatchQuietDigest, pusher.now)

	return pusher
}

// StartDigestScheduler starts durable due-digest delivery for production apps.
// Direct unit tests usually call FlushDueAt with a controlled clock.
func (pusher *NotifyPusher) StartDigestScheduler() {
	if pusher.digest != nil {
		pusher.digest.Start()
	}
}

// Close stops the digest scheduler. Existing in-flight immediate notifications
// are owned by their caller/email queue and are not cancelled by this switch.
func (pusher *NotifyPusher) Close() {
	if pusher.digest != nil {
		pusher.digest.Close()
	}
}

// FlushQuietDigestDueAt deterministically flushes due digest rows at now.
// It is used by tests and operational checks; the production scheduler calls
// the same logic on its ticker.
func (pusher *NotifyPusher) FlushQuietDigestDueAt(ctx context.Context, now time.Time) error {
	if pusher.digest == nil {
		return nil
	}
	return pusher.digest.FlushDueAt(ctx, now)
}

func (pusher *NotifyPusher) loadHelper() {
	var (
		helper = pusher.helper
		conf   = pusher.conf
	)

	// Telegram
	tgConf := conf.Telegram
	if tgConf.Enabled {
		if telegramService, err := telegram.New(tgConf.ApiToken); err == nil {
			telegramService.AddReceivers(tgConf.Receivers...)
			helper.UseServices(telegramService)
		} else {
			log.Error("[Notify] Telegram service init error: ", err)
		}
	}

	// 钉钉
	dingTalkConf := conf.DingTalk
	if dingTalkConf.Enabled {
		dingTalkService := dingding.New(&dingding.Config{Token: dingTalkConf.Token, Secret: dingTalkConf.Secret})
		helper.UseServices(dingTalkService)
	}

	// Slack
	slackConf := conf.Slack
	if slackConf.Enabled {
		slackService := slack.New(slackConf.OauthToken)
		slackService.AddReceivers(slackConf.Receivers...)
		helper.UseServices(slackService)
	}

	// LINE
	LINEConf := conf.LINE
	if LINEConf.Enabled {
		if lineService, err := line.New(pusher.conf.LINE.ChannelSecret, pusher.conf.LINE.ChannelAccessToken); err == nil {
			lineService.AddReceivers(LINEConf.Receivers...)
			helper.UseServices(lineService)
		} else {
			log.Error("[Notify] LINE service init error: ", err)
		}
	}
}
