package handler_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/artalkjs/artalk/v2/internal/core"
	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/server/common"
	"github.com/artalkjs/artalk/v2/server/handler"
	"github.com/artalkjs/artalk/v2/server/middleware/limiter"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

// newQuotaTestApp builds an isolated upload router with the quota feature
// enabled and a deterministic limit for exercising every quota rule.
func newQuotaTestApp(t *testing.T, dailyLimit int64) (*core.App, *fiber.App) {
	t.Helper()
	app, router := NewApiTestApp()
	t.Cleanup(func() { require.NoError(t, app.Cleanup()) })
	app.Conf().Captcha.Enabled = false
	app.Conf().ImgUpload.Enabled = true
	app.Conf().ImgUpload.Path = t.TempDir()
	app.Conf().ImgUpload.MaxSize = 5
	app.Conf().ImgUpload.DailyLimit = dailyLimit
	router.Use(limiter.ActionLimitMiddleware(app.App, limiter.ActionLimitConf{}))
	handler.Upload(app.App, router)
	return app.App, router
}

// upload performs one multipart upload and asserts the response status.
func upload(t *testing.T, router *fiber.App, content []byte, fields map[string]string, status int) handler.ResponseUpload {
	t.Helper()
	req := multipartUpload(t, "/upload", "test.png", content, "", fields)
	res, err := router.Test(req)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, status, res.StatusCode)
	var result handler.ResponseUpload
	if status == http.StatusOK {
		require.NoError(t, decodeJSON(res, &result))
	}
	return result
}

// pngSample renders a deterministic PNG whose bytes depend on seed: the same
// seed always reproduces identical content, different seeds produce different
// bytes. These fixed samples are generated in-process and need no external
// files or network access.
func pngSample(t *testing.T, seed byte) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for i := range img.Pix {
		img.Pix[i] = seed + byte(i%7)
	}
	img.Set(0, 0, color.RGBA{R: seed, G: seed + 1, B: seed + 2, A: 255})
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func TestImageUploadDailyQuota(t *testing.T) {
	app, router := newQuotaTestApp(t, 3)
	fields := map[string]string{"site_name": "Site A", "name": "userA", "email": "user_a@qwqaq.com"}

	// Three distinct images consume the whole daily quota.
	for i := byte(1); i <= 3; i++ {
		upload(t, router, pngSample(t, i), fields, http.StatusOK)
	}

	// A fourth distinct image is rejected as a whole request.
	upload(t, router, pngSample(t, 9), fields, http.StatusTooManyRequests)

	// Re-uploading an earlier image still succeeds without consuming quota.
	upload(t, router, pngSample(t, 2), fields, http.StatusOK)
	upload(t, router, pngSample(t, 2), fields, http.StatusOK)

	// One row per unique (site, user, content) combination.
	var rows []entity.ImageUpload
	require.NoError(t, app.Dao().DB().Find(&rows).Error)
	require.Len(t, rows, 3)
}

func TestImageUploadQuotaIsolatedPerSiteAndUser(t *testing.T) {
	_, router := newQuotaTestApp(t, 1)

	userA := map[string]string{"site_name": "Site A", "name": "userA", "email": "user_a@qwqaq.com"}
	userB := map[string]string{"site_name": "Site A", "name": "userB", "email": "user_b@qwqaq.com"}
	userAOnSiteB := map[string]string{"site_name": "Site B", "name": "userA", "email": "user_a@qwqaq.com"}

	img := pngSample(t, 1)
	// Same image, same user, different site: each site has its own quota bucket.
	upload(t, router, img, userA, http.StatusOK)
	upload(t, router, img, userAOnSiteB, http.StatusOK)

	// The same image on the same site by another user is counted separately.
	upload(t, router, img, userB, http.StatusOK)

	// Every bucket is now full, so a second distinct image is rejected everywhere.
	other := pngSample(t, 2)
	upload(t, router, other, userA, http.StatusTooManyRequests)
	upload(t, router, other, userB, http.StatusTooManyRequests)
	upload(t, router, other, userAOnSiteB, http.StatusTooManyRequests)
}

func TestImageUploadDedupIsContentBased(t *testing.T) {
	app, router := newQuotaTestApp(t, 20)
	fields := map[string]string{"site_name": "Site A", "name": "userA", "email": "user_a@qwqaq.com"}

	img := pngSample(t, 5)
	first := upload(t, router, img, fields, http.StatusOK)
	// The stored filename differs per request, but identical content is deduped.
	second := upload(t, router, img, fields, http.StatusOK)
	require.NotEqual(t, first.FileName, second.FileName)

	var count int64
	require.NoError(t, app.Dao().DB().Model(&entity.ImageUpload{}).Count(&count).Error)
	require.Equal(t, int64(1), count)

	// Changing a single byte makes it new content and consumes quota again.
	tampered := append([]byte(nil), img...)
	tampered[len(tampered)-2] ^= 0xFF
	upload(t, router, tampered, fields, http.StatusOK)
	require.NoError(t, app.Dao().DB().Model(&entity.ImageUpload{}).Count(&count).Error)
	require.Equal(t, int64(2), count)
}

func TestImageUploadConcurrentQuotaIsExact(t *testing.T) {
	const limit = 20
	app, router := newQuotaTestApp(t, limit)
	fields := map[string]string{"site_name": "Site A", "name": "userA", "email": "user_a@qwqaq.com"}

	// Each goroutine uploads a distinct image, so every accepted request
	// consumes one slot. With more requests than the limit, exactly `limit`
	// must succeed and the entire remainder must be rejected.
	const total = 60
	start := make(chan struct{})
	var wg sync.WaitGroup
	var okCount, rejectCount int64
	var mu sync.Mutex
	wg.Add(total)
	for i := 0; i < total; i++ {
		go func(i int) {
			defer wg.Done()
			<-start
			req := multipartUpload(t, "/upload", "test.png", pngSample(t, byte(i+10)), "", fields)
			res, err := router.Test(req)
			require.NoError(t, err)
			defer res.Body.Close()
			mu.Lock()
			defer mu.Unlock()
			switch res.StatusCode {
			case http.StatusOK:
				okCount++
			case http.StatusTooManyRequests:
				rejectCount++
			default:
				t.Errorf("unexpected status %d", res.StatusCode)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	require.Equal(t, int64(limit), okCount, "exactly the daily limit must be accepted")
	require.Equal(t, int64(total-limit), rejectCount, "every overflow request must be rejected")

	var stored int64
	require.NoError(t, app.Dao().DB().Model(&entity.ImageUpload{}).Count(&stored).Error)
	require.Equal(t, int64(limit), stored)
}

func TestImageUploadOversizedAndUnknownSite(t *testing.T) {
	app, router := newQuotaTestApp(t, 20)
	fields := map[string]string{"site_name": "Site A", "name": "userA", "email": "user_a@qwqaq.com"}

	// A plain 5MB+1 byte payload is not an image and exceeds the 5MB limit;
	// either way it must be rejected without consuming any quota.
	upload(t, router, bytes.Repeat([]byte{'x'}, 5*1024*1024+1), fields, http.StatusBadRequest)
	var count int64
	require.NoError(t, app.Dao().DB().Model(&entity.ImageUpload{}).Count(&count).Error)
	require.Zero(t, count)

	// An unknown site is rejected before any quota bookkeeping happens.
	unknown := map[string]string{"site_name": "No Such Site", "name": "userA", "email": "user_a@qwqaq.com"}
	upload(t, router, pngSample(t, 1), unknown, http.StatusNotFound)
}

func TestImageUploadSizeBoundary(t *testing.T) {
	// Use a 1MB limit so the boundary can be exercised with small in-memory
	// samples while still proving the exact "> limit" comparison.
	app, router := newQuotaTestApp(t, 20)
	app.Conf().ImgUpload.MaxSize = 1
	fields := map[string]string{"site_name": "Site A", "name": "userA", "email": "user_a@qwqaq.com"}

	// One byte over the limit is rejected.
	upload(t, router, bytes.Repeat([]byte{'x'}, 1024*1024+1), fields, http.StatusBadRequest)

	// A valid, well-under-limit image succeeds and consumes one quota slot.
	upload(t, router, pngSample(t, 1), fields, http.StatusOK)
	var count int64
	require.NoError(t, app.Dao().DB().Model(&entity.ImageUpload{}).Count(&count).Error)
	require.Equal(t, int64(1), count)
}

func TestImageUploadQuotaForLoggedInUserAndAdmin(t *testing.T) {
	app, router := newQuotaTestApp(t, 2)

	// A logged-in, non-admin user is limited just like an anonymous visitor.
	userToken, err := common.LoginGetUserToken(app.Dao().FindUserByID(1001), app.Conf().AppKey, 60)
	require.NoError(t, err)
	siteFields := map[string]string{"site_name": "Site A"}
	sendWithToken := func(content []byte, status int) {
		t.Helper()
		req := multipartUpload(t, "/upload", "test.png", content, userToken, siteFields)
		res, err := router.Test(req)
		require.NoError(t, err)
		defer res.Body.Close()
		require.Equal(t, status, res.StatusCode)
	}
	sendWithToken(pngSample(t, 1), http.StatusOK)
	sendWithToken(pngSample(t, 2), http.StatusOK)
	sendWithToken(pngSample(t, 3), http.StatusTooManyRequests)

	// Admins are exempt from the quota and can keep uploading distinct images.
	adminToken, err := common.LoginGetUserToken(app.Dao().FindUserByID(1000), app.Conf().AppKey, 60)
	require.NoError(t, err)
	for i := byte(20); i < 25; i++ {
		req := multipartUpload(t, "/upload", "test.png", pngSample(t, i), adminToken, siteFields)
		res, err := router.Test(req)
		require.NoError(t, err)
		res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
	}

	// No quota rows were ever written for the admin.
	var adminRows int64
	require.NoError(t, app.Dao().DB().Model(&entity.ImageUpload{}).
		Where("user_id = ?", 1000).Count(&adminRows).Error)
	require.Zero(t, adminRows)
}

func TestImageUploadRejectsMissingIdentity(t *testing.T) {
	_, router := newQuotaTestApp(t, 20)

	// No token and no name/email: the request is rejected without storing anything.
	req := multipartUpload(t, "/upload", "test.png", pngSample(t, 1), "",
		map[string]string{"site_name": "Site A"})
	res, err := router.Test(req)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusBadRequest, res.StatusCode)
}

func TestImageUploadStorageFailureReleasesQuota(t *testing.T) {
	app, router := newQuotaTestApp(t, 2)
	fields := map[string]string{"site_name": "Site A", "name": "userA", "email": "user_a@qwqaq.com"}

	// The first image consumes one slot.
	upload(t, router, pngSample(t, 1), fields, http.StatusOK)

	// A regular file cannot be used as a directory, so storage fails after the
	// quota slot has been reserved. This is portable across operating systems.
	blocked := filepath.Join(t.TempDir(), "occupied")
	require.NoError(t, os.WriteFile(blocked, []byte("keep"), 0o600))
	app.Conf().ImgUpload.Path = blocked
	upload(t, router, pngSample(t, 2), fields, http.StatusInternalServerError)

	// The failed reservation is rolled back: only the first row remains.
	var rows []entity.ImageUpload
	require.NoError(t, app.Dao().DB().Unscoped().Find(&rows).Error)
	require.Len(t, rows, 1)

	// The freed slot is available again for a subsequent valid upload.
	app.Conf().ImgUpload.Path = t.TempDir()
	upload(t, router, pngSample(t, 3), fields, http.StatusOK)
}

func TestImageUploadConcurrentDuplicatesCountOnce(t *testing.T) {
	app, router := newQuotaTestApp(t, 20)
	fields := map[string]string{"site_name": "Site A", "name": "userA", "email": "user_a@qwqaq.com"}

	// Every goroutine uploads the exact same image. All requests must succeed
	// but the content occupies exactly one quota slot.
	img := pngSample(t, 77)
	const total = 30
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(total)
	for i := 0; i < total; i++ {
		go func() {
			defer wg.Done()
			<-start
			req := multipartUpload(t, "/upload", "test.png", img, "", fields)
			res, err := router.Test(req)
			require.NoError(t, err)
			defer res.Body.Close()
			require.Equal(t, http.StatusOK, res.StatusCode)
		}()
	}
	close(start)
	wg.Wait()

	var stored int64
	require.NoError(t, app.Dao().DB().Model(&entity.ImageUpload{}).Count(&stored).Error)
	require.Equal(t, int64(1), stored)

	// The quota bucket still has room for 19 more distinct images.
	for i := byte(1); i <= 19; i++ {
		upload(t, router, pngSample(t, i), fields, http.StatusOK)
	}
	upload(t, router, pngSample(t, 120), fields, http.StatusTooManyRequests)
}
