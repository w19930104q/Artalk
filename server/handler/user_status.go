package handler

import (
	"github.com/artalkjs/artalk/v2/internal/core"
	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/server/common"
	"github.com/gofiber/fiber/v2"
)

type ParamsUserStatus struct {
	Name  string `query:"name" json:"name" validate:"optional"`   // The username
	Email string `query:"email" json:"email" validate:"optional"` // The user email
}

type ResponseUserStatus struct {
	IsAdmin     bool     `json:"is_admin"`
	IsLogin     bool     `json:"is_login"`
	GlobalAdmin bool     `json:"global_admin,omitempty"`
	SiteIDs     []uint   `json:"site_ids,omitempty"`
	SiteNames   []string `json:"site_names,omitempty"`
}

// @Id           GetUserStatus
// @Summary      Get Login Status
// @Description  Get user login status by header Authorization
// @Tags         Auth
// @Security     ApiKeyAuth
// @Param        user  query  ParamsUserStatus  true  "The user to query"
// @Produce      json
// @Success      200  {object}  ResponseUserStatus
// @Router       /user/status  [get]
func UserStatus(app *core.App, router fiber.Router) {
	router.Get("/user/status", func(c *fiber.Ctx) error {
		var p ParamsUserStatus
		if isOK, resp := common.ParamsDecode(c, &p); !isOK {
			return resp
		}

		resp := ResponseUserStatus{
			IsLogin: common.CheckIsAdminReq(app, c),
		}

		if user, err := common.GetUserByReq(app, c); err == nil && !user.IsEmpty() {
			resp.IsAdmin = user.IsAdmin
			applyUserSiteScope(app, &resp, user)
		} else if p.Email != "" && p.Name != "" {
			resp.IsAdmin = app.Dao().IsAdminUserByNameEmail(p.Name, p.Email)
			if resp.IsAdmin {
				user := app.Dao().FindUser(p.Name, p.Email)
				if !user.IsEmpty() {
					applyUserSiteScope(app, &resp, user)
				}
			}
		}

		return common.RespData(c, resp)
	})
}

func applyUserSiteScope(app *core.App, resp *ResponseUserStatus, user entity.User) {
	scope := common.ResolveSiteScope(app.Dao(), user)
	resp.GlobalAdmin = scope.Global
	resp.SiteNames = scope.SiteNames
	if !scope.Global {
		resp.SiteIDs = app.Dao().FindUserManagedSiteIDs(user.ID)
	}
}
