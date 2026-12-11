package download

import (
	"strconv"

	"github.com/cng1985/nwatch/internal/platform/errors"
	"github.com/cng1985/nwatch/internal/platform/middleware"
	"github.com/cng1985/nwatch/internal/platform/response"
	"github.com/gin-gonic/gin"
)

// Controller 负责离线下载的路由注册与协议绑定。
type Controller struct {
	resource *Resource
}

func NewController(resource *Resource) *Controller {
	return &Controller{resource: resource}
}

// RegisterRoutes 注册离线下载路由。
func (ctl *Controller) RegisterRoutes(public *gin.RouterGroup, authed *gin.RouterGroup) {
	authed.GET("/downloads", middleware.Permit("download.read"), ctl.list)
	authed.POST("/downloads", middleware.Permit("download.write"), ctl.create)
	authed.POST("/downloads/torrent", middleware.Permit("download.write"), ctl.torrent)
	authed.POST("/downloads/:id/pause", middleware.Permit("download.write"), ctl.pause)
	authed.POST("/downloads/:id/resume", middleware.Permit("download.write"), ctl.resume)
	authed.DELETE("/downloads/:id", middleware.Permit("download.write"), ctl.delete)
}

func (ctl *Controller) list(c *gin.Context) {
	result, err := ctl.resource.List(c.Request.Context())
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) create(c *gin.Context) {
	var request CreateRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.resource.Create(c.Request.Context(), &request)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) torrent(c *gin.Context) {
	file, _, err := c.Request.FormFile("file")
	if err != nil {
		response.HandleError(c, errors.BadRequest("请选择种子文件"))
		return
	}
	defer file.Close()
	result, err := ctl.resource.CreateTorrent(c.Request.Context(), c.PostForm("name"), file)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) pause(c *gin.Context) {
	id, ok := taskID(c)
	if !ok {
		return
	}
	result, err := ctl.resource.Pause(c.Request.Context(), id)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) resume(c *gin.Context) {
	id, ok := taskID(c)
	if !ok {
		return
	}
	result, err := ctl.resource.Resume(c.Request.Context(), id)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) delete(c *gin.Context) {
	id, ok := taskID(c)
	if !ok {
		return
	}
	result, err := ctl.resource.Delete(c.Request.Context(), id)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func taskID(c *gin.Context) (uint, bool) {
	raw := c.Param("id")
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		response.HandleError(c, errors.BadRequest("无效的任务编号"))
		return 0, false
	}
	return uint(id), true
}
