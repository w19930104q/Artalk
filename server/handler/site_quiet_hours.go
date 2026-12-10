package handler

import (
	"strings"
	"time"

	"github.com/artalkjs/artalk/v2/internal/core"
	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/internal/i18n"
	"github.com/artalkjs/artalk/v2/internal/quiethours"
	"github.com/artalkjs/artalk/v2/server/common"
	"github.com/gofiber/fiber/v2"
)

// SiteQuietHoursNested is the optional nested representation accepted by the
// site API. Flat and legacy alias fields are accepted as well.
type SiteQuietHoursNested struct {
	Enabled  *bool   `json:"enabled,omitempty"`
	Start    *string `json:"start,omitempty"`
	End      *string `json:"end,omitempty"`
	Timezone *string `json:"timezone,omitempty"`
}

// SiteQuietHoursParams contains every accepted site-level DND field name.
type SiteQuietHoursParams struct {
	QuietHoursEnabled   *bool                 `json:"quiet_hours_enabled,omitempty"`
	QuietHoursStart     *string               `json:"quiet_hours_start,omitempty"`
	QuietHoursEnd       *string               `json:"quiet_hours_end,omitempty"`
	QuietHoursTimezone  *string               `json:"quiet_hours_timezone,omitempty"`
	DoNotDisturb        *bool                 `json:"do_not_disturb,omitempty"`
	DoNotDisturbEnabled *bool                 `json:"do_not_disturb_enabled,omitempty"`
	QuietStart          *string               `json:"quiet_start,omitempty"`
	QuietEnd            *string               `json:"quiet_end,omitempty"`
	QuietHours          *SiteQuietHoursNested `json:"quiet_hours,omitempty"`
}

type ParamsSiteQuietHoursUpdate struct {
	SiteQuietHoursParams
}

type ResponseSiteQuietHoursUpdate struct {
	entity.SiteDTO
}

// applySiteQuietHours validates and merges optional DND parameters into a site.
// Pointer fields preserve an existing value when the request omits that field.
func applySiteQuietHours(site *entity.Site, params SiteQuietHoursParams) error {
	if site.QuietHoursStart == "" {
		site.QuietHoursStart = quiethours.DefaultStart
	}
	if site.QuietHoursEnd == "" {
		site.QuietHoursEnd = quiethours.DefaultEnd
	}

	enabled := site.QuietHoursEnabled
	if params.QuietHoursEnabled != nil {
		enabled = *params.QuietHoursEnabled
	}
	if params.QuietHours != nil && params.QuietHours.Enabled != nil {
		enabled = *params.QuietHours.Enabled
	}
	if params.DoNotDisturb != nil {
		enabled = *params.DoNotDisturb
	}
	if params.DoNotDisturbEnabled != nil {
		enabled = *params.DoNotDisturbEnabled
	}
	site.QuietHoursEnabled = enabled

	start := site.QuietHoursStart
	if params.QuietHoursStart != nil {
		start = *params.QuietHoursStart
	}
	if params.QuietHours != nil && params.QuietHours.Start != nil {
		start = *params.QuietHours.Start
	}
	if params.QuietStart != nil {
		start = *params.QuietStart
	}
	normalizedStart, err := quiethours.NormalizeClock(start)
	if err != nil {
		return err
	}
	site.QuietHoursStart = normalizedStart

	end := site.QuietHoursEnd
	if params.QuietHoursEnd != nil {
		end = *params.QuietHoursEnd
	}
	if params.QuietHours != nil && params.QuietHours.End != nil {
		end = *params.QuietHours.End
	}
	if params.QuietEnd != nil {
		end = *params.QuietEnd
	}
	normalizedEnd, err := quiethours.NormalizeClock(end)
	if err != nil {
		return err
	}
	site.QuietHoursEnd = normalizedEnd

	timezone := site.QuietHoursTimezone
	if params.QuietHoursTimezone != nil {
		timezone = *params.QuietHoursTimezone
	}
	if params.QuietHours != nil && params.QuietHours.Timezone != nil {
		timezone = *params.QuietHours.Timezone
	}
	timezone = strings.TrimSpace(timezone)
	if timezone != "" {
		if _, err := time.LoadLocation(timezone); err != nil {
			return err
		}
	}
	site.QuietHoursTimezone = timezone

	return nil
}

// @Id           UpdateSiteQuietHours
// @Summary      Update site quiet hours
// @Description  Enable or disable site-level quiet hours and configure the daily window.
// @Tags         Site
// @Security     ApiKeyAuth
// @Param        id    path  int                         true  "The site ID you want to update"
// @Param        site  body  ParamsSiteQuietHoursUpdate  true  "The quiet-hours configuration"
// @Accept       json
// @Produce      json
// @Success      200  {object}  ResponseSiteQuietHoursUpdate
// @Failure      400  {object}  Map{msg=string}
// @Failure      403  {object}  Map{msg=string}
// @Failure      404  {object}  Map{msg=string}
// @Router       /sites/{id}/quiet-hours [put]
// SiteQuietHoursUpdate provides a narrow per-site switch endpoint.
func SiteQuietHoursUpdate(app *core.App, router fiber.Router) {
	update := func(c *fiber.Ctx) error {
		id, _ := c.ParamsInt("id")

		var p ParamsSiteQuietHoursUpdate
		if isOK, resp := common.ParamsDecode(c, &p); !isOK {
			return resp
		}

		site := app.Dao().FindSiteByID(uint(id))
		if site.IsEmpty() {
			return common.RespError(c, 404, i18n.T("{{name}} not found", Map{"name": i18n.T("Site")}))
		}

		if err := applySiteQuietHours(&site, p.SiteQuietHoursParams); err != nil {
			return common.RespError(c, 400, err.Error())
		}
		if err := app.Dao().UpdateSite(&site); err != nil {
			return common.RespError(c, 500, i18n.T("{{name}} save failed", Map{"name": i18n.T("Site")}))
		}

		return common.RespData(c, ResponseSiteQuietHoursUpdate{
			SiteDTO: app.Dao().BuildSiteDTO(&site),
		})
	}

	router.Put("/sites/:id/quiet-hours", common.AdminGuard(app, update))
}
