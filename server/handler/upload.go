package handler

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"strings"
	"syscall"
	"time"

	"github.com/artalkjs/artalk/v2/internal/config"
	"github.com/artalkjs/artalk/v2/internal/core"
	"github.com/artalkjs/artalk/v2/internal/dao"
	"github.com/artalkjs/artalk/v2/internal/entity"
	"github.com/artalkjs/artalk/v2/internal/i18n"
	"github.com/artalkjs/artalk/v2/internal/log"
	atksync "github.com/artalkjs/artalk/v2/internal/sync"
	"github.com/artalkjs/artalk/v2/internal/utils"
	"github.com/artalkjs/artalk/v2/server/common"
	"github.com/gofiber/fiber/v2"
)

type ParamsUpload struct {
	SiteName string `json:"site_name" form:"site_name" validate:"required"` // 图片归属的站点
	Name     string `json:"name" form:"name"`                               // 匿名用户昵称
	Email    string `json:"email" form:"email"`                             // 匿名用户邮箱
	Link     string `json:"link" form:"link"`                               // 匿名用户链接
}

type ResponseUpload struct {
	FileType  string `json:"file_type" enum:"image"`
	FileName  string `json:"file_name"`
	PublicURL string `json:"public_url"`
}

// uploadKeyMutex serializes the quota check-and-reserve step for the same
// (site, user) inside this process. Different sites or users still run in
// parallel. The database unique index additionally guards deployments with
// several processes sharing one database.
var uploadKeyMutex = atksync.NewKeyMutex[string]()

// @Id           Upload
// @Summary      Upload
// @Description  Upload file from this endpoint
// @Tags         Upload
// @Param        file           formData  file    true   "Upload file"
// @Param        site_name      formData  string  true   "Site name the image belongs to"
// @Param        name           formData  string  false  "Visitor name (anonymous uploads)"
// @Param        email          formData  string  false  "Visitor email (anonymous uploads)"
// @Param        link           formData  string  false  "Visitor link (anonymous uploads)"
// @Security     ApiKeyAuth
// @Accept       mpfd
// @Produce      json
// @Success      200  {object}  ResponseUpload
// @Failure      400  {object}  Map{msg=string}
// @Failure      403  {object}  Map{msg=string}
// @Failure      429  {object}  Map{msg=string}
// @Failure      500  {object}  Map{msg=string}
// @Router       /upload  [post]
func Upload(app *core.App, router fiber.Router) {
	router.Post("/upload", common.LimiterGuard(app, func(c *fiber.Ctx) error {
		// 功能开关 (管理员始终开启)
		isAdmin := common.CheckIsAdminReq(app, c)
		if !app.Conf().ImgUpload.Enabled && !isAdmin {
			return common.RespError(c, 403, i18n.T("Image upload forbidden"), common.Map{
				"img_upload_enabled": false,
			})
		}

		// 传入参数解析
		var p ParamsUpload
		if isOK, resp := common.ParamsDecode(c, &p); !isOK {
			return resp
		}

		// 解析站点，额度按站点隔离
		site, ok, resp := common.CheckSiteExist(app, c, p.SiteName)
		if !ok {
			return resp
		}

		// 图片大小限制 (Based on content length)
		if app.Conf().ImgUpload.MaxSize != 0 {
			if int64(c.Request().Header.ContentLength()) > app.Conf().ImgUpload.MaxSize*1024*1024 {
				return common.RespError(c, 400, i18n.T("Image exceeds {{file_size}} limit", Map{
					"file_size": fmt.Sprintf("%dMB", app.Conf().ImgUpload.MaxSize),
				}))
			}
		}

		// 获取 Form
		file, err := c.FormFile("file")
		if err != nil {
			log.Error(err)
			return common.RespError(c, 500, "File read failed")
		}

		// 打开文件
		src, err := file.Open()
		if err != nil {
			log.Error(err)
			return common.RespError(c, 500, "File open failed")
		}
		defer src.Close()

		// 读取文件
		buf, err := io.ReadAll(src)
		if err != nil {
			log.Error(err)
			return common.RespError(c, 500, "File read failed")
		}

		// 大小限制 (Based on content read)
		if app.Conf().ImgUpload.MaxSize != 0 {
			if int64(len(buf)) > app.Conf().ImgUpload.MaxSize*1024*1024 {
				return common.RespError(c, 400, i18n.T("Image exceeds {{file_size}} limit", Map{
					"file_size": fmt.Sprintf("%dMB", app.Conf().ImgUpload.MaxSize),
				}))
			}
		}

		// 文件格式判断
		// The http.DetectContentType function reads the first 512 bytes of a file
		// and uses these bytes (aka the magic number) to determine the file's content type.
		// @link https://mimesniff.spec.whatwg.org/
		// @link https://developer.mozilla.org/zh-CN/docs/Web/HTTP/Basics_of_HTTP/MIME_types
		fileMine := http.DetectContentType(buf)
		allowMines := []string{
			"image/jpeg", "image/png", "image/gif", "image/webp", "image/bmp",
			// "image/svg+xml",
		}
		if !utils.ContainsStr(allowMines, fileMine) {
			return common.RespError(c, 400, i18n.T("Unsupported formats"))
		}

		// 解析上传者身份，额度按用户隔离。
		// 已登录用户以 token 为准；未登录的访客凭昵称 + 邮箱匹配或创建用户。
		// 放在文件校验之后，非法请求不会创建任何用户或额度记录。
		var user entity.User
		if !isAdmin {
			user, err = common.GetUserByReq(app, c)
			if errors.Is(err, common.ErrTokenNotProvided) {
				user, err = getUpdateAnonymousUser(app, p.Name, p.Email, p.Link, c.IP(),
					string(c.Request().Header.UserAgent()))
				if err != nil {
					if errors.Is(err, fiber.ErrForbidden) {
						return common.RespError(c, 403, i18n.T("Admin access required"), common.Map{"need_login": true})
					}
					return common.RespError(c, 400, i18n.T("{{name}} is required", common.Map{
						"name": i18n.T("Name") + "/" + i18n.T("Email"),
					}))
				}
			} else if err != nil {
				log.Error("[Upload] Get user error: ", err)
				return common.RespError(c, 403, i18n.T("Login required"), common.Map{"need_login": true})
			}
		}

		// 内容哈希：只有字节完全相同的图片才算重复
		contentHash := dao.ImageUploadHash(buf)

		// 额度控制 (管理员不受限制)
		//
		// 同一 (站点, 用户) 的并发上传在此串行化，配合数据库唯一索引，
		// 保证"检查剩余额度 -> 写入占用记录"是原子的；超额的请求整批拒绝，
		// 不会出现只放行前几张的情况。
		reserved := false
		if !isAdmin {
			lock := uploadKeyMutex.GetLock(site.Name + "\x00" + fmt.Sprint(user.ID))
			lock.Lock()
			alreadyExisted, reserveErr := app.Dao().ReserveImageUpload(
				site.Name, user.ID, contentHash, "", app.Conf().ImgUpload.DailyLimit, time.Now())
			if reserveErr != nil {
				// No deferred unlock has been registered yet, so unlock explicitly.
				lock.Unlock()
				if errors.Is(reserveErr, dao.ErrImageUploadQuotaExceeded) {
					return common.RespError(c, 429, i18n.T("Daily image upload limit exceeded"), common.Map{
						"daily_limit": app.Conf().ImgUpload.DailyLimit,
					})
				}
				log.Error("[Upload] reserve quota error: ", reserveErr)
				return common.RespError(c, 500, i18n.T("Upload failed"))
			}
			reserved = !alreadyExisted
			// The lock is released when the handler returns. Any releaseQuota()
			// call on the failure path therefore runs while still holding the
			// lock, so later requests never observe a stale quota count.
			defer lock.Unlock()
		}

		// 存储失败时释放本次占用，失败的上传不消耗额度
		releaseQuota := func() {
			if reserved {
				if delErr := app.Dao().DeleteImageUploadRecord(site.Name, user.ID, contentHash); delErr != nil {
					log.Error("[Upload] release quota error: ", delErr)
				}
			}
		}

		// 图片文件名
		mineToExts := map[string]string{
			"image/jpeg": ".jpg",
			"image/png":  ".png",
			"image/gif":  ".gif",
			"image/webp": ".webp",
			"image/bmp":  ".bmp",
			// "image/svg+xml": ".svg",
		}

		t := time.Now()
		// The random suffix keeps filenames unique even when concurrent uploads
		// share the same millisecond timestamp.
		filename := t.Format("20060102-150405.000") + "-" + utils.RandomString(8) + mineToExts[fileMine]

		// 创建图片目标文件
		if err := utils.EnsureDir(app.Conf().ImgUpload.Path); err != nil {
			log.Error(err)
			releaseQuota()
			return common.RespError(c, 500, "Folder creation failed")
		}

		fileFullPath := strings.TrimSuffix(app.Conf().ImgUpload.Path, "/") + "/" + filename
		dst, err := os.Create(fileFullPath)
		if err != nil {
			log.Error(err)
			releaseQuota()
			return common.RespError(c, 500, "File creation failed")
		}
		defer dst.Close()

		// 写入图片文件
		if _, err = dst.Write(buf); err != nil {
			log.Error(err)
			releaseQuota()
			return common.RespError(c, 500, "File write failed")
		}

		// 生成外部可访问链接
		baseURL := app.Conf().ImgUpload.PublicPath
		if baseURL == "" {
			baseURL = config.IMG_UPLOAD_PUBLIC_PATH
		}

		var imgURL string
		if utils.ValidateURL(baseURL) {
			// full url
			imgURL = strings.TrimSuffix(baseURL, "/") + "/" + filename
		} else {
			// relative path
			imgURL = path.Join(baseURL, filename)
		}

		// 使用 upgit
		if app.Conf().ImgUpload.Upgit.Enabled {
			upgitURL := execUpgitUpload(app.Conf().ImgUpload.Upgit.Exec, fileFullPath)
			if upgitURL == "" || !utils.ValidateURL(upgitURL) {
				// 上传失败，删除源图片文件
				var err = os.Remove(fileFullPath)
				if err != nil {
					log.Error(err)
				}

				releaseQuota()
				log.Error("[IMG_UPLOAD] [upgit] upgit output: ", upgitURL)
				return common.RespError(c, 500, i18n.T("Upload image via {{method}} failed", Map{"method": "upgit"}))
			}

			// 上传成功，删除本地文件
			if app.Conf().ImgUpload.Upgit.DelLocal {
				var err = os.Remove(fileFullPath)
				if err != nil {
					log.Error(err)
				}
			}

			// 使用从 upgit 获取的图片 URL
			imgURL = upgitURL
		}

		// 记录实际存储文件名，便于审计与清理
		if reserved {
			if err := app.Dao().UpdateImageUploadFileName(site.Name, user.ID, contentHash, filename); err != nil {
				log.Error("[Upload] update record file name error: ", err)
			}
		}

		// 响应数据
		return common.RespData(c, ResponseUpload{
			FileType:  "image",
			FileName:  filename,
			PublicURL: imgURL,
		})
	}))
}

// Call UpGit to upload images
func execUpgitUpload(execCommand string, filename string) string {
	LogTag := "[IMG_UPLOAD] [upgit] "

	// Separate the command and arguments
	cmdStrSplitted := strings.Split(execCommand, " ")

	// For security reasons, Artalk no longer allows you to specify the executable file path of UpGit.
	// execApp := cmdStrSplitted[0]
	execApp := "upgit"

	execArgs := cmdStrSplitted[1:]
	execArgs = append(execArgs, filename)

	// Execute the command
	cmd := exec.Command(execApp, execArgs...)
	stdout, _ := cmd.StdoutPipe()

	if err := cmd.Start(); err != nil {
		log.Error(LogTag, "cmd.Start: ", err)
		return ""
	}

	result, _ := io.ReadAll(stdout)
	if err := cmd.Wait(); err != nil {
		if exiterr, ok := err.(*exec.ExitError); ok {
			if status, ok := exiterr.Sys().(syscall.WaitStatus); ok {
				log.Error(LogTag, "Exit Status: ", status.ExitStatus())
			}
		} else {
			log.Error(LogTag, "cmd.Wait: ", err)
		}

		return ""
	}

	return strings.TrimSpace(string(result))
}
