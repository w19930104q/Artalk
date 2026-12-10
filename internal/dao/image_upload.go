package dao

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/artalkjs/artalk/v2/internal/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrImageUploadQuotaExceeded is returned when the daily per-site per-user
// quota does not have room for a brand-new image.
var ErrImageUploadQuotaExceeded = errors.New("daily image upload quota exceeded")

// isDatabaseLocked reports whether an error is a transient write-lock
// contention. SQLite (including its WAL mode) can return SQLITE_BUSY when two
// transactions try to upgrade to a write lock at the same time; the operation
// is safe to retry. Client/server databases rely on row locks instead.
func isDatabaseLocked(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "sqlite_busy") ||
		strings.Contains(msg, "sqlite_locked") ||
		strings.Contains(msg, "try restarting transaction") ||
		strings.Contains(msg, "lock wait timeout")
}

// withLockRetry reruns fn when the database reports a transient lock conflict.
func withLockRetry(fn func() error) error {
	const maxAttempts = 10
	delay := 5 * time.Millisecond
	var err error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err = fn(); !isDatabaseLocked(err) {
			return err
		}
		time.Sleep(delay)
		if delay < 100*time.Millisecond {
			delay *= 2
		}
	}
	return err
}

// ImageUploadHash returns the content identity of an uploaded image.
// Two uploads share a hash only when their bytes are identical.
func ImageUploadHash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// CountImageUploadsSince counts the distinct images recorded for one user on
// one site since the given time. Each stored record represents one unique
// (site, user, content) combination, so re-uploading the same content never
// raises the count.
func (dao *Dao) CountImageUploads(siteName string, userID uint, since time.Time) (int64, error) {
	var count int64
	err := dao.db.Model(&entity.ImageUpload{}).
		Where("site_name = ? AND user_id = ? AND created_at >= ?", siteName, userID, since).
		Count(&count).Error
	return count, err
}

// ReserveImageUpload records one image upload against the daily quota.
//
// It must be called while holding the per-(site, user) upload lock. The
// whole check-and-insert runs in a single transaction: when the number of
// distinct images uploaded since the start of the day already reaches
// dailyLimit, the request is rejected without inserting anything. Existing
// records for identical content are reused, so repeated uploads pass without
// consuming the quota.
//
// A zero dailyLimit disables the quota.
func (dao *Dao) ReserveImageUpload(siteName string, userID uint, hash, fileName string,
	dailyLimit int64, now time.Time) (alreadyExisted bool, err error) {
	err = withLockRetry(func() error {
		// A fresh transaction per attempt: once SQLite has returned BUSY the
		// current transaction must be rolled back before it can succeed.
		return dao.db.Transaction(func(tx *gorm.DB) error {
			existed := false
			defer func() { alreadyExisted = existed }()

			// Serialize quota transactions for the same (site, user) across
			// processes. The lock row is created on first use and then pinned
			// with a row lock. On SQLite the locking clause is a no-op but the
			// database still permits a single writer at a time.
			lockRow := entity.ImageUploadLock{SiteName: siteName, UserID: userID}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&lockRow).Error; err != nil {
				return err
			}
			// Row locks are only available on client/server databases. SQLite
			// serializes writers itself, and SQL Server uses a different locking
			// syntax that GORM does not generate; both rely on the unique index
			// and the lock-retry wrapper instead.
			switch tx.Dialector.Name() {
			case "mysql", "postgres":
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
					Where("site_name = ? AND user_id = ?", siteName, userID).
					Find(&[]entity.ImageUploadLock{}).Error; err != nil {
					return err
				}
			}

			// Rejecting an already-known duplicate is cheap and needs no quota
			// bookkeeping. The unique index remains the authoritative guard for
			// races between processes.
			var sameCount int64
			if err := tx.Model(&entity.ImageUpload{}).
				Where("site_name = ? AND user_id = ? AND hash = ?", siteName, userID, hash).
				Count(&sameCount).Error; err != nil {
				return err
			}
			if sameCount > 0 {
				existed = true
				return nil
			}

			if dailyLimit > 0 {
				dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

				var count int64
				if err := tx.Model(&entity.ImageUpload{}).
					Where("site_name = ? AND user_id = ? AND created_at >= ?", siteName, userID, dayStart).
					Count(&count).Error; err != nil {
					return err
				}

				if count >= dailyLimit {
					return ErrImageUploadQuotaExceeded
				}
			}

			record := entity.ImageUpload{
				SiteName: siteName,
				UserID:   userID,
				Hash:     hash,
				FileName: fileName,
			}

			// The unique index (site_name, user_id, hash) makes concurrent
			// insertion safe: a racing identical upload reuses the same row
			// instead of failing or double counting.
			result := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "site_name"}, {Name: "user_id"}, {Name: "hash"}},
				DoNothing: true,
			}).Create(&record)
			if result.Error != nil {
				return result.Error
			}
			// RowsAffected is 0 only when another process inserted the same
			// content first; that content already paid for the quota, so this
			// request is treated as a free duplicate rather than an error.
			existed = result.RowsAffected == 0

			// Cross-process safety net: another process may have filled the last
			// quota slot between our count and our insert. Re-check inside the
			// same transaction and roll the insert back if the bucket overflowed.
			if dailyLimit > 0 && !existed {
				dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
				var finalCount int64
				if err := tx.Model(&entity.ImageUpload{}).
					Where("site_name = ? AND user_id = ? AND created_at >= ?", siteName, userID, dayStart).
					Count(&finalCount).Error; err != nil {
					return err
				}
				if finalCount > dailyLimit {
					return ErrImageUploadQuotaExceeded
				}
			}
			return nil
		})
	})
	return alreadyExisted, err
}

// DeleteImageUploadRecord releases a reservation when the file could not be
// stored, so failed uploads never consume quota.
func (dao *Dao) DeleteImageUploadRecord(siteName string, userID uint, hash string) error {
	// Hard delete: a rolled-back reservation must free the unique (site, user,
	// hash) slot and disappear from the daily quota count.
	return dao.db.Unscoped().Where("site_name = ? AND user_id = ? AND hash = ?", siteName, userID, hash).
		Delete(&entity.ImageUpload{}).Error
}

// UpdateImageUploadFileName stores the final file name of a successful upload.
func (dao *Dao) UpdateImageUploadFileName(siteName string, userID uint, hash, fileName string) error {
	return dao.db.Model(&entity.ImageUpload{}).
		Where("site_name = ? AND user_id = ? AND hash = ?", siteName, userID, hash).
		Update("file_name", fileName).Error
}
