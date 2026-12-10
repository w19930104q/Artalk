package handler_test

import (
	"encoding/json"
	"testing"

	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/internal/quiethours"
	"github.com/artalkjs/artalk/v2/server/common"
	"github.com/artalkjs/artalk/v2/server/handler"
	"github.com/stretchr/testify/require"
)

func quietHoursBoolPtr(v bool) *bool       { return &v }
func quietHoursStringPtr(v string) *string { return &v }

func TestSiteQuietHoursConfiguration(t *testing.T) {
	app, router := NewApiTestApp()
	t.Cleanup(func() { require.NoError(t, app.Cleanup()) })

	handler.SiteCreate(app.App, router)
	handler.SiteList(app.App, router)
	handler.SiteUpdate(app.App, router)
	handler.SiteQuietHoursUpdate(app.App, router)

	adminToken, err := common.LoginGetUserToken(app.Dao().FindUserByID(1000), app.Conf().AppKey, 60)
	require.NoError(t, err)
	readerToken, err := common.LoginGetUserToken(app.Dao().FindUserByID(1001), app.Conf().AppKey, 60)
	require.NoError(t, err)

	// The narrow endpoint accepts the product-facing "do_not_disturb" alias.
	body := map[string]any{
		"do_not_disturb": true,
		"quiet_start":    "22:30",
		"quiet_end":      "07:30",
	}
	data := flowRequest(t, router, "PUT", "/sites/1000/quiet-hours", body, adminToken, 200)
	var site entity.SiteDTO
	require.NoError(t, json.Unmarshal(data, &site))
	require.True(t, site.QuietHoursEnabled)
	require.Equal(t, "22:30", site.QuietHoursStart)
	require.Equal(t, "07:30", site.QuietHoursEnd)
	require.True(t, site.DoNotDisturb)
	require.True(t, site.DoNotDisturbEnabled)
	require.Equal(t, "22:30", site.QuietStart)
	require.Equal(t, "07:30", site.QuietEnd)

	persisted := app.Dao().FindSiteByID(1000)
	require.True(t, persisted.QuietHoursEnabled)
	require.Equal(t, "22:30", persisted.QuietHoursStart)
	require.Equal(t, "07:30", persisted.QuietHoursEnd)

	// Site configuration is admin-only.
	flowRequest(t, router, "PUT", "/sites/1000/quiet-hours", body, readerToken, 403)

	// Invalid clock values are rejected before persistence.
	flowRequest(t, router, "PUT", "/sites/1000/quiet-hours",
		map[string]any{"quiet_hours_start": "25:00"}, adminToken, 400)

	// The standard site update can toggle the canonical field while omitted
	// schedule values preserve the previously saved clock range.
	update := handler.ParamsSiteUpdate{
		Name: "Site A",
		Urls: []string{"http://localhost:8080/", "https://qwqaq.com"},
		SiteQuietHoursParams: handler.SiteQuietHoursParams{
			QuietHoursEnabled: quietHoursBoolPtr(false),
		},
	}
	data = flowRequest(t, router, "PUT", "/sites/1000", update, adminToken, 200)
	require.NoError(t, json.Unmarshal(data, &site))
	require.False(t, site.QuietHoursEnabled)
	require.Equal(t, "22:30", site.QuietHoursStart)
	require.Equal(t, "07:30", site.QuietHoursEnd)

	// Nested quiet_hours payloads use the canonical default schedule.
	nested := map[string]any{
		"quiet_hours": map[string]any{
			"enabled": true,
			"start":   "23:00",
			"end":     "08:00",
		},
	}
	data = flowRequest(t, router, "PUT", "/sites/1000/quiet-hours", nested, adminToken, 200)
	require.NoError(t, json.Unmarshal(data, &site))
	require.True(t, site.QuietHoursEnabled)
	require.Equal(t, quiethours.DefaultStart, site.QuietHoursStart)
	require.Equal(t, quiethours.DefaultEnd, site.QuietHoursEnd)

	// Site creation can persist the switch and custom window in one request.
	create := handler.ParamsSiteCreate{
		Name: "DND Create Site",
		Urls: []string{"https://dnd.example.org"},
		SiteQuietHoursParams: handler.SiteQuietHoursParams{
			DoNotDisturb:    quietHoursBoolPtr(true),
			QuietHoursStart: quietHoursStringPtr("23:00"),
			QuietHoursEnd:   quietHoursStringPtr("08:00"),
		},
	}
	data = flowRequest(t, router, "POST", "/sites", create, adminToken, 200)
	var created entity.SiteDTO
	require.NoError(t, json.Unmarshal(data, &created))
	require.True(t, created.QuietHoursEnabled)
	require.Equal(t, "23:00", created.QuietHoursStart)
	require.Equal(t, "08:00", created.QuietHoursEnd)
	require.True(t, app.Dao().FindSiteByID(created.ID).QuietHoursEnabled)
}
