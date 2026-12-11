package handler

import (
	"fmt"
	"strings"

	"github.com/artalkjs/artalk/v2/internal/core"
	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/internal/i18n"
	"github.com/artalkjs/artalk/v2/server/common"
	"github.com/gofiber/fiber/v2"
)

type ParamsSiteAdminsUpdate struct {
	UserIDs  []uint `json:"user_ids"`
	AdminIDs []uint `json:"admin_ids"`
}

type ResponseSiteAdmins struct {
	Site   entity.SiteDTO        `json:"site"`
	Admins []entity.AdminUserDTO `json:"admins"`
}

func resolveRequestedSiteIDs(app *core.App, siteIDs []uint, siteNames []string) ([]uint, error) {
	seen := make(map[uint]struct{})
	resolved := make([]uint, 0, len(siteIDs)+len(siteNames))
	add := func(id uint) {
		if id == 0 {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		resolved = append(resolved, id)
	}

	for _, siteID := range siteIDs {
		if app.Dao().FindSiteByID(siteID).IsEmpty() {
			return nil, fmt.Errorf("site %d not found", siteID)
		}
		add(siteID)
	}
	for _, name := range siteNames {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		site := app.Dao().FindSite(name)
		if site.IsEmpty() {
			return nil, fmt.Errorf("site `%s` not found", name)
		}
		add(site.ID)
	}
	return resolved, nil
}

// SiteAdminRoutes manages the explicit administrator allowlist for a site.
func SiteAdminRoutes(app *core.App, router fiber.Router) {
	router.Get("/sites/:id/admins", common.GlobalAdminGuard(app, func(c *fiber.Ctx) error {
		id, _ := c.ParamsInt("id")
		site := app.Dao().FindSiteByID(uint(id))
		if site.IsEmpty() {
			return common.RespError(c, fiber.StatusNotFound, i18n.T("{{name}} not found", Map{"name": i18n.T("Site")}))
		}

		admins := make([]entity.AdminUserDTO, 0)
		for _, userID := range app.Dao().FindSiteAdminUserIDs(site.ID) {
			user := app.Dao().FindUserByID(userID)
			if user.IsEmpty() {
				continue
			}
			admins = append(admins, app.Dao().BuildAdminUserDTO(&user))
		}

		return common.RespData(c, ResponseSiteAdmins{
			Site:   app.Dao().BuildSiteDTO(&site),
			Admins: admins,
		})
	}))

	router.Put("/sites/:id/admins", common.GlobalAdminGuard(app, func(c *fiber.Ctx) error {
		id, _ := c.ParamsInt("id")
		site := app.Dao().FindSiteByID(uint(id))
		if site.IsEmpty() {
			return common.RespError(c, fiber.StatusNotFound, i18n.T("{{name}} not found", Map{"name": i18n.T("Site")}))
		}

		var p ParamsSiteAdminsUpdate
		if isOK, resp := common.ParamsDecode(c, &p); !isOK {
			return resp
		}

		requestedIDs := append(append([]uint{}, p.UserIDs...), p.AdminIDs...)
		requestedSet := make(map[uint]struct{}, len(requestedIDs))
		for _, userID := range requestedIDs {
			if userID == 0 {
				continue
			}
			if app.Dao().FindUserByID(userID).IsEmpty() {
				return common.RespError(c, fiber.StatusBadRequest, i18n.T("{{name}} not found", Map{"name": i18n.T("User")}))
			}
			requestedSet[userID] = struct{}{}
		}

		previousUserIDs := app.Dao().FindSiteAdminUserIDs(site.ID)
		if err := app.Dao().ReplaceSiteAdmins(site.ID, requestedIDs); err != nil {
			return common.RespError(c, fiber.StatusInternalServerError, i18n.T("{{name}} save failed", Map{"name": i18n.T("Site")}))
		}

		// Promote newly assigned accounts and remove admin rights from accounts
		// whose last explicit site assignment was removed. Configuration admins
		// and legacy unassigned admins are outside this relation lifecycle.
		for userID := range requestedSet {
			user := app.Dao().FindUserByID(userID)
			if !user.IsAdmin {
				user.IsAdmin = true
				if err := app.Dao().UpdateUser(&user); err != nil {
					return common.RespError(c, fiber.StatusInternalServerError, i18n.T("{{name}} save failed", Map{"name": i18n.T("User")}))
				}
			}
		}
		for _, userID := range previousUserIDs {
			if _, stillRequested := requestedSet[userID]; stillRequested {
				continue
			}
			if len(app.Dao().FindUserManagedSiteIDs(userID)) > 0 {
				continue
			}
			user := app.Dao().FindUserByID(userID)
			if user.IsEmpty() || user.IsInConf {
				continue
			}
			user.IsAdmin = false
			if err := app.Dao().UpdateUser(&user); err != nil {
				return common.RespError(c, fiber.StatusInternalServerError, i18n.T("{{name}} save failed", Map{"name": i18n.T("User")}))
			}
		}

		admins := make([]entity.AdminUserDTO, 0, len(requestedSet))
		for userID := range requestedSet {
			user := app.Dao().FindUserByID(userID)
			if !user.IsEmpty() {
				admins = append(admins, app.Dao().BuildAdminUserDTO(&user))
			}
		}
		return common.RespData(c, ResponseSiteAdmins{
			Site:   app.Dao().BuildSiteDTO(&site),
			Admins: admins,
		})
	}))
}
