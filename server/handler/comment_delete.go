package handler

import (
	"github.com/artalkjs/artalk/v2/internal/core"
	"github.com/artalkjs/artalk/v2/internal/i18n"
	"github.com/artalkjs/artalk/v2/server/common"
	"github.com/gofiber/fiber/v2"
)

// @Id           DeleteComment
// @Summary      Delete Comment
// @Description  Delete a specific comment
// @Tags         Comment
// @Param        id       path  int               true  "The comment ID you want to delete"
// @Security     ApiKeyAuth
// @Produce      json
// @Success      200  {object}  Map{}
// @Failure      403  {object}  Map{msg=string}
// @Failure      404  {object}  Map{msg=string}
// @Failure      500  {object}  Map{msg=string}
// @Router       /comments/{id}  [delete]
func CommentDelete(app *core.App, router fiber.Router) {
	router.Delete("/comments/:id", common.AdminGuard(app, func(c *fiber.Ctx) error {
		id, _ := c.ParamsInt("id")
		commentLock := commentUpdateLocks.GetLock(uint(id))
		commentLock.Lock()
		defer commentLock.Unlock()

		adminUser, authErr := common.GetUserByReq(app, c)
		if authErr != nil || !adminUser.IsAdmin {
			return common.RespError(c, fiber.StatusForbidden, i18n.T("Admin access required"), Map{"need_login": true})
		}
		siteScope := common.ResolveSiteScope(app.Dao(), adminUser)

		// find comment
		comment := app.Dao().FindComment(uint(id))
		if comment.IsEmpty() {
			return common.RespError(c, 404, i18n.T("{{name}} not found", Map{"name": i18n.T("Comment")}))
		}
		if !siteScope.CanManageSite(comment.SiteName) {
			return common.RespError(c, fiber.StatusForbidden, i18n.T("Admin access required"), Map{
				"need_site_admin": true,
				"site_name":       comment.SiteName,
			})
		}

		// 删除主评论
		if err := app.Dao().DelComment(&comment); err != nil {
			return common.RespError(c, 500, i18n.T("{{name}} deletion failed", Map{"name": i18n.T("Comment")}))
		}

		// 删除子评论
		if err := app.Dao().DelCommentChildren(comment.ID); err != nil {
			return common.RespError(c, 500, i18n.T("{{name}} deletion failed", Map{"name": i18n.T("Sub-comment")}))
		}

		return common.RespSuccess(c)
	}))
}
