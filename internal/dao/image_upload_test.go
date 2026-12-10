package dao_test

import (
	"testing"
	"time"

	"github.com/artalkjs/artalk/v2/internal/dao"
	"github.com/artalkjs/artalk/v2/internal/db"
	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/stretchr/testify/require"
)

func TestReserveImageUploadQuotaAndDedup(t *testing.T) {
	d, ddb := newTestDao(t)
	defer db.CloseDB(ddb)

	// GORM stamps CreatedAt with the real clock, so drive the test with now().
	now := time.Now()
	const limit int64 = 3

	// The first `limit` distinct images fill the daily bucket.
	for i := 0; i < int(limit); i++ {
		existed, err := d.ReserveImageUpload("Site A", 1001, "hash-a-"+string(rune('a'+i)),
			"file.png", limit, now)
		require.NoError(t, err)
		require.False(t, existed)
	}

	// A new distinct image over the limit is rejected without writing.
	_, err := d.ReserveImageUpload("Site A", 1001, "hash-new", "file.png", limit, now)
	require.ErrorIs(t, err, dao.ErrImageUploadQuotaExceeded)

	// Re-reserving an existing hash succeeds and reports it as already present,
	// without consuming any additional quota.
	existed, err := d.ReserveImageUpload("Site A", 1001, "hash-a-a", "file2.png", limit, now)
	require.NoError(t, err)
	require.True(t, existed)

	count, err := d.CountImageUploads("Site A", 1001, now.Add(-time.Hour))
	require.NoError(t, err)
	require.Equal(t, limit, count)

	// The same image on another site has its own bucket.
	existed, err = d.ReserveImageUpload("Site B", 1001, "hash-a-a", "file.png", limit, now)
	require.NoError(t, err)
	require.False(t, existed)

	// Records from before today do not count against today's quota.
	todayCount, err := d.CountImageUploads("Site A", 1001, time.Date(now.Year(), now.Month(), now.Day(),
		0, 0, 0, 0, now.Location()))
	require.NoError(t, err)
	require.Equal(t, limit, todayCount)

	// A bucket queried from tomorrow sees no rows from today.
	tomorrowCount, err := d.CountImageUploads("Site A", 1001, now.Add(24*time.Hour))
	require.NoError(t, err)
	require.Zero(t, tomorrowCount)

	// Releasing a reservation frees the slot again.
	require.NoError(t, d.DeleteImageUploadRecord("Site A", 1001, "hash-a-a"))
	count, err = d.CountImageUploads("Site A", 1001, now.Add(-time.Hour))
	require.NoError(t, err)
	require.Equal(t, limit-1, count)

	// The freed slot accepts a new image again.
	existed, err = d.ReserveImageUpload("Site A", 1001, "hash-replacement", "file.png", limit, now)
	require.NoError(t, err)
	require.False(t, existed)

	// A zero limit disables quota enforcement entirely.
	existed, err = d.ReserveImageUpload("Site A", 1001, "hash-unlimited", "file.png", 0, now)
	require.NoError(t, err)
	require.False(t, existed)
}

func TestImageUploadHashIsContentBased(t *testing.T) {
	require.Equal(t, dao.ImageUploadHash([]byte("same")), dao.ImageUploadHash([]byte("same")))
	require.NotEqual(t, dao.ImageUploadHash([]byte("a")), dao.ImageUploadHash([]byte("b")))
	require.Len(t, dao.ImageUploadHash([]byte("x")), 64) // SHA-256 hex length
}

func TestReserveImageUploadCreatesLockRowOnce(t *testing.T) {
	d, ddb := newTestDao(t)
	defer db.CloseDB(ddb)

	now := time.Now()
	for i := 0; i < 3; i++ {
		_, err := d.ReserveImageUpload("Site A", 1001, "h"+string(rune('a'+i)), "f.png", 10, now)
		require.NoError(t, err)
	}

	// Exactly one lock row exists for the (site, user) pair regardless of
	// how many reservations ran.
	var lockCount int64
	require.NoError(t, ddb.Model(&entity.ImageUploadLock{}).
		Where("site_name = ? AND user_id = ?", "Site A", 1001).Count(&lockCount).Error)
	require.Equal(t, int64(1), lockCount)

	// A second (site, user) pair gets its own lock row.
	_, err := d.ReserveImageUpload("Site A", 1002, "h1", "f.png", 10, now)
	require.NoError(t, err)
	var secondLockCount int64
	require.NoError(t, ddb.Model(&entity.ImageUploadLock{}).
		Where("site_name = ? AND user_id = ?", "Site A", 1002).Count(&secondLockCount).Error)
	require.Equal(t, int64(1), secondLockCount)
}
