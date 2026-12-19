package desktop

import (
	"encoding/json"
	stderrors "errors"
	"fmt"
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
	authed.POST("/desktop/sessions/:id/uploads", use, ctl.beginUpload)
	authed.PUT("/desktop/sessions/:id/uploads/:batch", use, ctl.writeUpload)
	authed.POST("/desktop/sessions/:id/uploads/:batch/commit", use, ctl.commitUpload)
	authed.DELETE("/desktop/sessions/:id/uploads/:batch", use, ctl.cancelUpload)
	authed.POST("/desktop/sessions/:id/download", use, ctl.downloadTicket)
	public.GET("/desktop/download", ctl.download)
	public.GET("/desktop/ws", ctl.ws)
}

func (ctl *Controller) beginUpload(c *gin.Context) {
	result, err := ctl.resource.BeginUpload(c.Request.Context(), c.Param("id"))
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

// writeUpload 收一段文件内容。请求体就是这一段，路径和位置放在地址里。
func (ctl *Controller) writeUpload(c *gin.Context) {
	offset, err := strconv.ParseInt(c.DefaultQuery("offset", "0"), 10, 64)
	if err != nil || offset < 0 {
		response.HandleError(c, errors.BadRequest("上传位置不正确"))
		return
	}
	dir := c.Query("dir") == "1"
	result, err := ctl.resource.WriteUpload(c.Request.Context(), c.Param("id"), c.Param("batch"), c.Query("path"), offset, dir, c.Request.Body)
	if err != nil {
		var tooBig *http.MaxBytesError
		if stderrors.As(err, &tooBig) {
			err = errors.TooLarge("一段内容不能超过 16MB")
		}
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) commitUpload(c *gin.Context) {
	result, err := ctl.resource.CommitUpload(c.Request.Context(), c.Param("id"), c.Param("batch"), usernameOf(c))
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) cancelUpload(c *gin.Context) {
	result, err := ctl.resource.CancelUpload(c.Request.Context(), c.Param("id"), c.Param("batch"))
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) downloadTicket(c *gin.Context) {
	input := struct {
		Index *int `json:"index"`
	}{}
	_ = c.ShouldBindJSON(&input)
	index := -1
	if input.Index != nil {
		index = *input.Index
	}
	result, err := ctl.resource.DownloadTicket(c.Request.Context(), c.Param("id"), usernameOf(c), index)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

// download 把远程电脑复制的文件发给浏览器。浏览器直接打开这个地址保存文件，
// 所以用一次性票据，出错时返回真实的状态码，浏览器才会把这次下载标成失败。
func (ctl *Controller) download(c *gin.Context) {
	if !ctl.hub.Enabled() {
		c.String(http.StatusForbidden, ErrDisabled.Error())
		return
	}
	sessionID, index, user, err := ctl.hub.RedeemDownload(strings.TrimSpace(c.Query("ticket")))
	if err != nil {
		c.String(http.StatusUnauthorized, "票据无效或已过期")
		return
	}
	item, err := ctl.hub.OpenDownload(sessionID, index)
	if err != nil {
		c.String(http.StatusConflict, err.Error())
		return
	}
	defer item.Close()
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", attachment(item.Name))
	if item.Single {
		c.Header("Content-Type", "application/octet-stream")
		c.Header("Content-Length", strconv.FormatInt(item.Size, 10))
	} else {
		c.Header("Content-Type", "application/zip")
	}
	c.Status(http.StatusOK)
	out := &countWriter{w: c.Writer}
	if err := item.WriteTo(c.Request.Context(), out); err != nil {
		slog.Warn("远程桌面下载文件失败", "user", user, "session", sessionID, "name", item.Name, "bytes", out.n, "err", err.Error())
		// 内容已经发出去一部分，只能断开连接，让浏览器知道文件不完整。
		if conn, _, hijackErr := c.Writer.Hijack(); hijackErr == nil {
			_ = conn.Close()
		}
		return
	}
	slog.Info("远程桌面下载文件", "user", user, "session", sessionID, "name", item.Name, "count", item.Count(), "bytes", out.n)
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// attachment 给出下载用的文件名。旧浏览器看 ASCII 名，新浏览器看 UTF-8 名。
func attachment(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "download"
	}
	var plain strings.Builder
	for _, r := range name {
		if r < 0x20 || r > 0x7e || r == '"' || r == '\\' || r == '/' {
			plain.WriteByte('_')
			continue
		}
		plain.WriteRune(r)
	}
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, plain.String(), url.PathEscape(name))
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
	// 浏览器接上时，第一帧往往已经画进会话，但还没人收。先请远程电脑重画整屏，再等画面到位后发给浏览器。
	if refresh, ok := sess.screen.(Refresher); ok {
		refresh.Refresh()
		// 重连时上沿常常还没重画。刚连上就再要一次整屏，远程电脑有时会忽略，稍后再要一次。
		sess.waitPainted(600 * time.Millisecond)
		if !sess.painted() {
			refresh.Refresh()
			sess.waitPainted(2 * time.Second)
		}
	}
	width, height := sess.Size()
	sess.mu.Lock()
	clipText := sess.clip != nil && sess.clipText
	clipFiles := sess.clip != nil && sess.clipFiles
	filesMsg := sess.filesMsg
	sess.mu.Unlock()
	ready, _ := json.Marshal(map[string]any{"type": "ready", "width": width, "height": height, "clipboard": clipText, "files": clipFiles})
	if err := view.Write(websocket.TextMessage, ready); err != nil {
		return
	}
	if filesMsg != nil {
		if err := view.Write(websocket.TextMessage, filesMsg); err != nil {
			return
		}
	}
	sentW, sentH := width, height
	if err := writeDesktopFrames(view, sess.snapshot()); err != nil {
		return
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
			curW, curH := sess.Size()
			if curW != sentW || curH != sentH {
				msg, _ := json.Marshal(map[string]any{"type": "resize", "width": curW, "height": curH})
				if err := view.Write(websocket.TextMessage, msg); err != nil {
					return
				}
				sentW, sentH = curW, curH
				if err := writeDesktopFrames(view, sess.snapshot()); err != nil {
					return
				}
				continue
			}
			if err := writeDesktopFrames(view, sess.takeDirty()); err != nil {
				return
			}
		case note := <-sess.events:
			if sess.current(gen) == nil {
				return
			}
			if err := view.Write(websocket.TextMessage, note); err != nil {
				return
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
	// 剪贴板里的文字最多 1MB，转成 JSON 后会更长一些。
	conn.SetReadLimit(4 << 20)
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

func writeDesktopFrames(view *viewer, frames []Bitmap) error {
	for _, frame := range frames {
		raw, ok := encodeBitmap(frame)
		if !ok {
			continue
		}
		if err := view.Write(websocket.BinaryMessage, raw); err != nil {
			return err
		}
	}
	return nil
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
