package common

import (
	"slices"
	"strings"

	"github.com/artalkjs/artalk/v2/internal/core"
	"github.com/artalkjs/artalk/v2/internal/dao"
	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/internal/i18n"
	"github.com/gofiber/fiber/v2"
)

// SiteScope describes the sites an administrator may manage. A scope with
// Global=true can access every site; otherwise SiteNames is the exact allowlist.
type SiteScope struct {
	User      entity.User
	Global    bool
	SiteNames []string
}

// ResolveSiteScope loads the administrator's site assignments. Administrators
// created by configuration and legacy administrators without assignments keep
// global access, which preserves existing single-site and multi-site deployments.
func ResolveSiteScope(d *dao.Dao, user entity.User) SiteScope {
	if !user.IsAdmin {
		return SiteScope{User: user}
	}
	if user.IsInConf {
		return SiteScope{User: user, Global: true}
	}

	siteNames := d.FindUserManagedSiteNames(user.ID)
	if len(siteNames) == 0 {
		return SiteScope{User: user, Global: true}
	}
	return SiteScope{User: user, SiteNames: siteNames}
}

func (s SiteScope) CanManageSite(siteName string) bool {
	if !s.User.IsAdmin {
		return false
	}
	if s.Global {
		return true
	}
	siteName = strings.TrimSpace(siteName)
	return slices.Contains(s.SiteNames, siteName)
}

// AllowedSiteNames returns nil for a global scope so query builders can retain
// their unrestricted legacy behavior. A non-nil slice, including an empty one,
// is an explicit allowlist.
func (s SiteScope) AllowedSiteNames() []string {
	if s.Global {
		return nil
	}
	return s.SiteNames
}

// RequireSiteScope authenticates the request and authorizes the named site.
func RequireSiteScope(app *core.App, c *fiber.Ctx, siteName string) (entity.User, SiteScope, bool) {
	user, err := GetUserByReq(app, c)
	if err != nil || !user.IsAdmin {
		_ = RespError(c, fiber.StatusForbidden, i18n.T("Admin access required"), Map{"need_login": true})
		return entity.User{}, SiteScope{}, false
	}

	scope := ResolveSiteScope(app.Dao(), user)
	if !scope.CanManageSite(siteName) {
		_ = RespError(c, fiber.StatusForbidden, i18n.T("Admin access required"), Map{
			"need_site_admin": true,
			"site_name":       strings.TrimSpace(siteName),
		})
		return user, scope, false
	}

	return user, scope, true
}

// GlobalAdminGuard protects platform-level administration such as user and site
// configuration. Site-scoped moderators may only use content moderation routes.
func GlobalAdminGuard(app *core.App, handler fiber.Handler) fiber.Handler {
	return AdminGuard(app, func(c *fiber.Ctx) error {
		user, err := GetUserByReq(app, c)
		if err != nil {
			return RespError(c, fiber.StatusUnauthorized, i18n.T("Login required"), Map{"need_auth_login": true})
		}
		scope := ResolveSiteScope(app.Dao(), user)
		if !scope.Global {
			return RespError(c, fiber.StatusForbidden, i18n.T("Admin access required"), Map{
				"need_global_admin": true,
			})
		}
		return handler(c)
	})
}
