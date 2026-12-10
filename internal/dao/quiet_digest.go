package dao

import (
	"time"

	"github.com/artalkjs/artalk/v2/internal/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CreateQuietDigestItem stores a deferred comment. Repeated notification
// attempts for the same comment are idempotent.
func (dao *Dao) CreateQuietDigestItem(item *entity.QuietDigestItem) error {
	return dao.DB().Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "comment_id"}},
		DoNothing: true,
	}).Create(item).Error
}

// FindDueQuietDigestItems returns pending rows whose quiet window has ended.
// The oldest rows are processed first to keep digest ordering stable.
func (dao *Dao) FindDueQuietDigestItems(now time.Time, limit int) ([]entity.QuietDigestItem, error) {
	var items []entity.QuietDigestItem
	query := dao.DB().
		Where("status = ? AND window_end <= ?", entity.QuietDigestStatusPending, now).
		Order("window_end ASC, id ASC")
	if limit > 0 {
		query = query.Limit(limit)
	}
	if err := query.Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// MarkQuietDigestItemsSent marks a complete dispatch batch as delivered.
func (dao *Dao) MarkQuietDigestItemsSent(ids []uint, sentAt time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	return dao.DB().Model(&entity.QuietDigestItem{}).
		Where("id IN ?", ids).
		Updates(map[string]any{
			"status":     entity.QuietDigestStatusSent,
			"sent_at":    sentAt,
			"last_error": "",
		}).Error
}

// RecordQuietDigestDispatchFailure keeps rows pending for a later tick and
// records the last delivery error for diagnostics.
func (dao *Dao) RecordQuietDigestDispatchFailure(ids []uint, cause error) error {
	if len(ids) == 0 || cause == nil {
		return nil
	}
	message := cause.Error()
	if len(message) > 1000 {
		message = message[:1000]
	}
	return dao.DB().Model(&entity.QuietDigestItem{}).
		Where("id IN ?", ids).
		Updates(map[string]any{
			"attempts":   gorm.Expr("attempts + 1"),
			"last_error": message,
		}).Error
}
