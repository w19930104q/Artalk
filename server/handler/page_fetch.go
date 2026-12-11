package handler

import (
	"github.com/artalkjs/artalk/v2/internal/core"
	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/internal/i18n"
	"github.com/artalkjs/artalk/v2/server/common"
	"github.com/gofiber/fiber/v2"
)

type ResponsePageFetch struct {
	entity.PageDTO
}

// @Id           FetchPage
// @Summary      Fetch Page Data
// @Description  Fetch the data of a specific page
// @Tags         Page
// @Security     ApiKeyAuth
// @Param        id       path  int                   true  "The page ID you want to fetch"
// @Accept       json
// @Produce      json
// @Success      200  {object}  ResponsePageFetch
// @Failure      404  {object}  Map{msg=string}
// @Failure      500  {object}  Map{msg=string}
// @Router       /pages/{id}/fetch  [post]
func PageFetch(app *core.App, router fiber.Router) {
	router.Post("/pages/:id/fetch", common.AdminGuard(app, func(c *fiber.Ctx) error {
		id, _ := c.ParamsInt("id")

		adminUser, authErr := common.GetUserByReq(app, c)
		if authErr != nil || !adminUser.IsAdmin {
			return common.RespError(c, fiber.StatusForbidden, i18n.T("Admin access required"), Map{"need_login": true})
		}
		siteScope := common.ResolveSiteScope(app.Dao(), adminUser)

		page := app.Dao().FindPageByID(uint(id))
		if page.IsEmpty() {
			return common.RespError(c, 404, i18n.T("{{name}} not found", Map{"name": i18n.T("Page")}))
		}
		if !siteScope.CanManageSite(page.SiteName) {
			return common.RespError(c, fiber.StatusForbidden, i18n.T("Admin access required"), Map{
				"need_site_admin": true,
				"site_name":       page.SiteName,
			})
		}

		if err := app.Dao().FetchPageFromURL(&page, app.Conf().TrustedDomains...); err != nil {
			return common.RespError(c, 500, i18n.T("Page fetch failed")+": "+err.Error())
		}

		return common.RespData(c, ResponsePageFetch{
			PageDTO: app.Dao().BuildPageDTO(&page),
		})
	}))
}
