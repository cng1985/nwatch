package files

import (
	stderrors "errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/cng1985/nwatch/internal/platform/errors"
	"github.com/cng1985/nwatch/internal/platform/middleware"
	"github.com/cng1985/nwatch/internal/platform/response"
	"github.com/gin-gonic/gin"
)

// Controller 负责电脑文件夹的路由注册与协议绑定。
type Controller struct {
	resource *Resource
}

func NewController(resource *Resource) *Controller {
	return &Controller{resource: resource}
}

// RegisterRoutes 注册电脑文件夹路由。
func (ctl *Controller) RegisterRoutes(public *gin.RouterGroup, authed *gin.RouterGroup) {
	authed.GET("/files/places", middleware.Permit("files.read"), ctl.places)
	authed.GET("/files", middleware.Permit("files.read"), ctl.list)
	authed.GET("/files/preview", middleware.Permit("files.read"), ctl.preview)
	authed.GET("/files/raw", middleware.Permit("files.read"), ctl.raw)
	authed.GET("/files/download", middleware.Permit("files.read"), ctl.download)
	authed.POST("/files/download", middleware.Permit("files.read"), ctl.downloadMany)
	authed.POST("/files/mkdir", middleware.Permit("files.write"), ctl.mkdir)
	authed.POST("/files/rename", middleware.Permit("files.write"), ctl.rename)
	authed.POST("/files/delete", middleware.Permit("files.write"), ctl.delete)
	authed.POST("/files/upload", middleware.Permit("files.write"), ctl.upload)
	authed.POST("/files/upload/resume", middleware.Permit("files.write"), ctl.openResume)
	authed.PUT("/files/upload/resume", middleware.Permit("files.write"), ctl.writeResume)
}

func (ctl *Controller) places(c *gin.Context) {
	result, err := ctl.resource.Places(c.Request.Context())
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) list(c *gin.Context) {
	var search ListSearch
	if err := c.ShouldBindQuery(&search); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.resource.List(c.Request.Context(), &search)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) preview(c *gin.Context) {
	var search PreviewSearch
	if err := c.ShouldBindQuery(&search); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.resource.Preview(c.Request.Context(), &search)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) raw(c *gin.Context) {
	file, info, err := ctl.resource.OpenRaw(c.Request.Context(), c.Query("path"))
	if err != nil {
		response.HandleError(c, err)
		return
	}
	defer file.Close()
	ctl.serve(c, info.Name(), info.ModTime(), file, true)
}

func (ctl *Controller) download(c *gin.Context) {
	bundle, err := ctl.resource.PrepareDownload(c.Request.Context(), &DownloadRequest{Path: c.Query("path")})
	if err != nil {
		response.HandleError(c, err)
		return
	}
	ctl.sendBundle(c, bundle)
}

func (ctl *Controller) downloadMany(c *gin.Context) {
	var request DownloadRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	bundle, err := ctl.resource.PrepareDownload(c.Request.Context(), &request)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	ctl.sendBundle(c, bundle)
}

func (ctl *Controller) mkdir(c *gin.Context) {
	var request MkdirRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.resource.Mkdir(c.Request.Context(), &request)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) rename(c *gin.Context) {
	var request RenameRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.resource.Rename(c.Request.Context(), &request)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) delete(c *gin.Context) {
	var request DeleteRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.resource.Delete(c.Request.Context(), &request)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) upload(c *gin.Context) {
	dir := strings.TrimSpace(c.Query("path"))
	if dir == "" {
		response.HandleError(c, errors.BadRequest("请先进入一个文件夹再上传"))
		return
	}
	up, err := ctl.resource.BeginUpload(c.Request.Context(), dir)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	reader, err := c.Request.MultipartReader()
	if err != nil {
		response.HandleError(c, errors.BadRequest("上传格式不正确"))
		return
	}
	saw := false
	relative := ""
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			if bodyTooLarge(err) {
				response.HandleError(c, errors.TooLarge("上传内容超过大小限制"))
				return
			}
			response.HandleError(c, errors.BadRequest("上传格式不正确"))
			return
		}
		switch part.FormName() {
		case "relative":
			raw, readErr := io.ReadAll(io.LimitReader(part, maxPathLen+1))
			part.Close()
			if readErr != nil || len(raw) > maxPathLen {
				response.HandleError(c, errors.BadRequest("路径不合法"))
				return
			}
			relative = string(raw)
		case "file":
			name := strings.TrimSpace(relative)
			if name == "" {
				name = uploadName(part)
			}
			relative = ""
			saw = true
			err = ctl.resource.SaveUpload(up, name, part)
			part.Close()
			if err != nil {
				response.HandleError(c, err)
				return
			}
		default:
			part.Close()
		}
	}
	if !saw {
		response.HandleError(c, errors.BadRequest("没有选择文件"))
		return
	}
	result, err := ctl.resource.FinishUpload(c.Request.Context(), up)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) openResume(c *gin.Context) {
	var request struct {
		Path string `json:"path"`
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.resource.OpenResume(c.Request.Context(), request.Path, request.Name, request.Size)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) writeResume(c *gin.Context) {
	offset, err := strconv.ParseInt(c.Query("offset"), 10, 64)
	if err != nil || offset < 0 {
		response.HandleError(c, errors.BadRequest("上传位置不正确"))
		return
	}
	result, err := ctl.resource.WriteResume(c.Request.Context(), c.Query("path"), c.Query("name"), offset, c.Request.Body)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) sendBundle(c *gin.Context, bundle Bundle) {
	if bundle.File != "" {
		file, err := os.Open(bundle.File)
		if err != nil {
			response.HandleError(c, fileError(err))
			return
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			response.HandleError(c, fileError(err))
			return
		}
		ctl.serve(c, bundle.Name, info.ModTime(), file, false)
		return
	}
	if err := checkZipBudget(bundle.Sources); err != nil {
		response.HandleError(c, fileError(err))
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", contentDisposition("attachment", bundle.Name))
	c.Status(http.StatusOK)
	if err := WriteZip(c.Writer, bundle.Sources); err != nil {
		slog.Warn("打包下载失败", "err", err.Error())
	}
}

func (ctl *Controller) serve(c *gin.Context, name string, mod time.Time, file io.ReadSeeker, inline bool) {
	disp := "attachment"
	if inline {
		disp = "inline"
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "sandbox")
	c.Header("Content-Type", mimeOf(name))
	c.Header("Content-Disposition", contentDisposition(disp, name))
	http.ServeContent(c.Writer, c.Request, name, mod, file)
}

func contentDisposition(kind, name string) string {
	if strings.TrimSpace(name) == "" {
		name = "download"
	}
	ext := filepath.Ext(name)
	var stem strings.Builder
	for _, r := range strings.TrimSuffix(name, ext) {
		if r < 0x20 || r == '"' || r == '\\' || r > 0x7e {
			stem.WriteByte('_')
			continue
		}
		stem.WriteRune(r)
	}
	base := strings.Trim(stem.String(), "._ ")
	if base == "" {
		base = "download"
	}
	if ext != "" && asciiOnly(ext) {
		base += ext
	}
	return fmt.Sprintf(`%s; filename="%s"; filename*=UTF-8''%s`, kind, base, url.PathEscape(name))
}

func asciiOnly(value string) bool {
	for _, r := range value {
		if r < 0x20 || r > 0x7e {
			return false
		}
	}
	return true
}

// uploadName 保留文件夹上传里的相对路径。Part.FileName 会按 RFC 7578 丢掉目录。
func uploadName(part *multipart.Part) string {
	if part == nil {
		return ""
	}
	_, params, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
	if err == nil {
		if name := params["filename"]; name != "" {
			return name
		}
	}
	return part.FileName()
}

func bodyTooLarge(err error) bool {
	var max *http.MaxBytesError
	if stderrors.As(err, &max) {
		return true
	}
	return err != nil && strings.Contains(err.Error(), "request body too large")
}
