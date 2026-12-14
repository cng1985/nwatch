package desktop

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cng1985/nwatch/internal/platform/errors"
	"github.com/cng1985/nwatch/internal/platform/middleware"
	"github.com/cng1985/nwatch/internal/platform/response"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// Controller 负责远程桌面的路由和画面连接。
type Controller struct {
	resource *Resource
	hub      *Hub
}

func NewController(resource *Resource, hub *Hub) *Controller {
	return &Controller{resource: resource, hub: hub}
}

var desktopUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 32 << 10,
	CheckOrigin:     sameOrigin,
}

// RegisterRoutes 注册远程桌面。WebSocket 使用一次性票据。
func (ctl *Controller) RegisterRoutes(public *gin.RouterGroup, authed *gin.RouterGroup) {
	read := middleware.Permit("desktop.read")
	write := middleware.Permit("desktop.write")
	use := middleware.Permit("desktop.use")
	authed.GET("/desktop", read, ctl.info)
	authed.GET("/desktop/hosts", read, ctl.hosts)
	authed.GET("/desktop/hosts/export", write, ctl.exportHosts)
	authed.POST("/desktop/hosts/import", write, ctl.importHosts)
	authed.POST("/desktop/hosts", write, ctl.createHost)
	authed.PUT("/desktop/hosts/:id", write, ctl.updateHost)
	authed.DELETE("/desktop/hosts/:id", write, ctl.deleteHost)
	authed.POST("/desktop/sessions", use, ctl.connect)
	authed.DELETE("/desktop/sessions/:id", use, ctl.disconnect)
	authed.POST("/desktop/sessions/:id/ticket", use, ctl.ticket)
	public.GET("/desktop/ws", ctl.ws)
}

func (ctl *Controller) info(c *gin.Context) {
	result, err := ctl.resource.Info(c.Request.Context())
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) hosts(c *gin.Context) {
	result, err := ctl.resource.ListHosts(c.Request.Context(), c.Query("q"))
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) exportHosts(c *gin.Context) {
	data, err := ctl.resource.ExportHosts(c.Request.Context())
	if err != nil {
		response.HandleError(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="nwatch-desktop-hosts.json"`)
	c.Data(http.StatusOK, "application/octet-stream", data)
}

func (ctl *Controller) importHosts(c *gin.Context) {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if err != nil || len(body) == 0 {
		response.HandleError(c, errors.BadRequest("导入文件是空的"))
		return
	}
	var file HostFile
	if err := json.Unmarshal(body, &file); err != nil {
		response.HandleError(c, errors.BadRequest("导入文件不是主机列表"))
		return
	}
	result, err := ctl.resource.ImportHosts(c.Request.Context(), usernameOf(c), &file)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) createHost(c *gin.Context) {
	var input HostRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.resource.CreateHost(c.Request.Context(), usernameOf(c), &input)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) updateHost(c *gin.Context) {
	id, ok := uintParam(c)
	if !ok {
		return
	}
	var input HostRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.resource.UpdateHost(c.Request.Context(), id, &input)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) deleteHost(c *gin.Context) {
	id, ok := uintParam(c)
	if !ok {
		return
	}
	result, err := ctl.resource.DeleteHost(c.Request.Context(), id)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) connect(c *gin.Context) {
	var input ConnectRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.resource.Connect(c.Request.Context(), usernameOf(c), &input)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) disconnect(c *gin.Context) {
	result, err := ctl.resource.Disconnect(c.Request.Context(), c.Param("id"))
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) ticket(c *gin.Context) {
	result, err := ctl.resource.Ticket(c.Request.Context(), c.Param("id"))
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) ws(c *gin.Context) {
	if !sameOrigin(c.Request) {
		response.HandleError(c, errors.Forbidden("不允许跨站连接远程桌面"))
		return
	}
	if !ctl.hub.Enabled() {
		response.HandleError(c, errors.Forbidden(ErrDisabled.Error()))
		return
	}
	sessionID, err := ctl.hub.Redeem(strings.TrimSpace(c.Query("ticket")))
	if err != nil {
		response.HandleError(c, errors.Unauthorized("票据无效或已过期"))
		return
	}
	sess, err := ctl.hub.Get(sessionID)
	if err != nil {
		response.HandleError(c, errors.NotFound("会话不存在或已断开"))
		return
	}
	conn, err := desktopUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		slog.Warn("远程桌面升级失败", "err", err.Error(), "session", sessionID)
		return
	}
	serveDesktop(conn, sess)
}

func serveDesktop(conn *websocket.Conn, sess *live) {
	gen, view := sess.attach(conn)
	if view == nil {
		_ = conn.Close()
		return
	}
	defer func() {
		sess.detach(gen)
		view.Close()
	}()
	width, height := sess.Size()
	ready, _ := json.Marshal(map[string]any{"type": "ready", "width": width, "height": height})
	if err := view.Write(websocket.TextMessage, ready); err != nil {
		return
	}
	for _, frame := range sess.snapshot() {
		raw, ok := encodeBitmap(frame)
		if !ok {
			continue
		}
		if err := view.Write(websocket.BinaryMessage, raw); err != nil {
			return
		}
	}
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		readDesktop(conn, sess)
	}()
	for {
		select {
		case <-sess.wake:
			if sess.current(gen) == nil {
				return
			}
			if !waitForQuiet(sess, readDone) {
				return
			}
			if sess.current(gen) == nil {
				return
			}
			for _, frame := range sess.takeDirty() {
				raw, ok := encodeBitmap(frame)
				if !ok {
					continue
				}
				if err := view.Write(websocket.BinaryMessage, raw); err != nil {
					return
				}
			}
		case <-sess.screen.Done():
			msg, _ := json.Marshal(map[string]any{"type": "close", "message": "远程桌面已断开"})
			_ = view.Write(websocket.TextMessage, msg)
			return
		case <-readDone:
			return
		}
	}
}

// waitForQuiet 等这一阵子的小块到齐再发送。画面还在进来时最多等 40 毫秒，停了 8 毫秒就发出去。
func waitForQuiet(sess *live, readDone <-chan struct{}) bool {
	quiet := time.NewTimer(8 * time.Millisecond)
	defer quiet.Stop()
	limit := time.NewTimer(40 * time.Millisecond)
	defer limit.Stop()
	for {
		select {
		case <-sess.wake:
			if !quiet.Stop() {
				select {
				case <-quiet.C:
				default:
				}
			}
			quiet.Reset(8 * time.Millisecond)
		case <-quiet.C:
			return true
		case <-limit.C:
			return true
		case <-sess.screen.Done():
			return true
		case <-readDone:
			return false
		}
	}
}

func readDesktop(conn *websocket.Conn, sess *live) {
	conn.SetReadLimit(1 << 16)
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var msg clientMsg
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		sess.handle(msg)
	}
}

func usernameOf(c *gin.Context) string {
	principal := middleware.PrincipalOf(c)
	if principal == nil {
		return ""
	}
	return principal.Username
}

func uintParam(c *gin.Context) (uint, bool) {
	n, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || n == 0 {
		response.HandleError(c, errors.BadRequest("编号不正确"))
		return 0, false
	}
	return uint(n), true
}

func sameOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	return strings.EqualFold(parsed.Host, r.Host)
}
