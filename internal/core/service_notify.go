package core

import (
	"context"
	"time"

	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/internal/notify_pusher"
)

var _ Service = (*NotifyService)(nil)

type NotifyService struct {
	app    *App
	pusher *notify_pusher.NotifyPusher
}

func NewNotifyService(app *App) *NotifyService {
	return &NotifyService{app: app}
}

func (s *NotifyService) Init() error {
	s.pusher = notify_pusher.NewNotifyPusher(&notify_pusher.NotifyPusherConf{
		AdminNotifyConf: s.app.Conf().AdminNotify,
		Dao:             s.app.Dao(),
		TimeZone:        s.app.Conf().TimeZone,
		EmailPush: func(notify *entity.Notify) error {
			emailService, err := AppService[*EmailService](s.app)
			if err != nil {
				return err
			}
			emailService.AsyncSend(notify)
			return nil
		},
		DigestEmailPush: func(subject, htmlBody, toAddr string) {
			emailService, err := AppService[*EmailService](s.app)
			if err != nil {
				return
			}
			emailService.AsyncSendTo(subject, htmlBody, toAddr)
		},
	})
	s.pusher.StartDigestScheduler()

	return nil
}

func (s *NotifyService) Dispose() error {
	if s.pusher != nil {
		s.pusher.Close()
	}
	s.pusher = nil

	return nil
}

func (s *NotifyService) Push(comment *entity.Comment, pComment *entity.Comment) error {
	s.pusher.Push(comment, pComment)
	return nil
}

// FlushQuietDigestDueAt flushes durable quiet-hours digest rows due at now.
// The background scheduler calls this automatically; it is also useful for
// deterministic operational checks and acceptance samples.
func (s *NotifyService) FlushQuietDigestDueAt(ctx context.Context, now time.Time) error {
	if s.pusher == nil {
		return nil
	}
	return s.pusher.FlushQuietDigestDueAt(ctx, now)
}
