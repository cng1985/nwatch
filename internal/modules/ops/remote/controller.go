package remote

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cng1985/nwatch/internal/modules/ops/files"
	"github.com/cng1985/nwatch/internal/platform/errors"
	"github.com/cng1985/nwatch/internal/platform/middleware"
	"github.com/cng1985/nwatch/internal/platform/response"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// Controller 负责远程终端的路由、终端连接和远程文件夹。
type Controller struct {
	resource *Resource
	hub      *Hub
}

func NewController(resource *Resource, hub *Hub) *Controller {
	return &Controller{resource: resource, hub: hub}
}

var remoteUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     sameOrigin,
}

// RegisterRoutes 注册远程终端。WebSocket 使用一次性票据。
func (ctl *Controller) RegisterRoutes(public *gin.RouterGroup, authed *gin.RouterGroup) {
	read := middleware.Permit("remote.read")
	write := middleware.Permit("remote.write")
	use := middleware.Permit("remote.use")
	authed.GET("/remote", read, ctl.info)
	authed.GET("/remote/hosts", read, ctl.hosts)
	authed.GET("/remote/hosts/export", write, ctl.exportHosts)
	authed.POST("/remote/hosts/import", write, ctl.importHosts)
	authed.POST("/remote/hosts", write, ctl.createHost)
	authed.PUT("/remote/hosts/:id", write, ctl.updateHost)
	authed.DELETE("/remote/hosts/:id", write, ctl.deleteHost)
	authed.GET("/remote/keys", read, ctl.keys)
	authed.POST("/remote/keys/generate", write, ctl.generateKey)
	authed.POST("/remote/keys", write, ctl.createKey)
	authed.POST("/remote/keys/:id/export", write, ctl.exportKey)
	authed.PUT("/remote/keys/:id", write, ctl.renameKey)
	authed.DELETE("/remote/keys/:id", write, ctl.deleteKey)
	authed.POST("/remote/sessions", use, ctl.connect)
	authed.DELETE("/remote/sessions/:id", use, ctl.disconnect)
	authed.POST("/remote/sessions/:id/ticket", use, ctl.ticket)
	authed.GET("/remote/sessions/:id/cwd", use, ctl.cwd)
	authed.GET("/remote/sessions/:id/stats", use, ctl.stats)
	authed.GET("/remote/sessions/:id/files/places", use, ctl.places)
	authed.GET("/remote/sessions/:id/files", use, ctl.list)
	authed.GET("/remote/sessions/:id/files/preview", use, ctl.preview)
	authed.GET("/remote/sessions/:id/files/raw", use, ctl.raw)
	authed.GET("/remote/sessions/:id/files/download", use, ctl.download)
	authed.POST("/remote/sessions/:id/files/download", use, ctl.downloadMany)
	authed.POST("/remote/sessions/:id/files/mkdir", use, ctl.mkdir)
	authed.POST("/remote/sessions/:id/files/rename", use, ctl.rename)
	authed.POST("/remote/sessions/:id/files/delete", use, ctl.remove)
	authed.POST("/remote/sessions/:id/files/upload", use, ctl.upload)
	authed.POST("/remote/sessions/:id/files/upload/resume", use, ctl.openResume)
	authed.PUT("/remote/sessions/:id/files/upload/resume", use, ctl.writeResume)
	public.GET("/remote/ws", ctl.ws)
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
	c.Header("Content-Disposition", `attachment; filename="nwatch-remote-hosts.json"`)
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

func (ctl *Controller) keys(c *gin.Context) {
	result, err := ctl.resource.ListKeys(c.Request.Context(), c.Query("q"))
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) createKey(c *gin.Context) {
	var input KeyRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.resource.CreateKey(c.Request.Context(), usernameOf(c), &input)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) generateKey(c *gin.Context) {
	var input KeyRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.resource.GenerateKey(c.Request.Context(), usernameOf(c), &input)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) exportKey(c *gin.Context) {
	id, ok := uintParam(c)
	if !ok {
		return
	}
	result, err := ctl.resource.ExportKey(c.Request.Context(), id, usernameOf(c))
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) renameKey(c *gin.Context) {
	id, ok := uintParam(c)
	if !ok {
		return
	}
	var input KeyRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.resource.RenameKey(c.Request.Context(), id, &input)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.SuccessResponse(c, result)
}

func (ctl *Controller) deleteKey(c *gin.Context) {
	id, ok := uintParam(c)
	if !ok {
		return
	}
	result, err := ctl.resource.DeleteKey(c.Request.Context(), id)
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
	if err := ctl.hub.CloseSession(c.Param("id")); err != nil {
		response.HandleError(c, mapFile(err))
		return
	}
	response.SuccessResponse(c, response.OK(map[string]bool{"closed": true}))
}

func (ctl *Controller) ticket(c *gin.Context) {
	ticket, err := ctl.hub.Issue(c.Param("id"))
	if err != nil {
		response.HandleError(c, mapFile(err))
		return
	}
	response.SuccessResponse(c, response.OK(map[string]string{"ticket": ticket}))
}

func (ctl *Controller) cwd(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	dir, err := ctl.hub.WorkingDir(ctx, c.Param("id"))
	if err != nil {
		response.HandleError(c, mapFile(err))
		return
	}
	response.SuccessResponse(c, response.OK(map[string]string{"path": dir}))
}

func (ctl *Controller) stats(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	result, err := ctl.hub.Stats(ctx, c.Param("id"))
	if err != nil {
		response.HandleError(c, mapFile(err))
		return
	}
	response.SuccessResponse(c, response.OK(result))
}

func (ctl *Controller) places(c *gin.Context) {
	result, err := ctl.hub.Places(c.Param("id"))
	if err != nil {
		response.HandleError(c, mapFile(err))
		return
	}
	response.SuccessResponse(c, response.OK(result))
}

func (ctl *Controller) list(c *gin.Context) {
	result, err := ctl.hub.List(c.Param("id"), c.Query("path"), c.Query("hidden") == "1")
	if err != nil {
		response.HandleError(c, mapFile(err))
		return
	}
	response.SuccessResponse(c, response.OK(result))
}

func (ctl *Controller) preview(c *gin.Context) {
	result, err := ctl.hub.Preview(c.Param("id"), c.Query("path"))
	if err != nil {
		response.HandleError(c, mapFile(err))
		return
	}
	response.SuccessResponse(c, response.OK(result))
}

func (ctl *Controller) raw(c *gin.Context) {
	file, info, err := ctl.hub.Open(c.Param("id"), c.Query("path"))
	if err != nil {
		response.HandleError(c, mapFile(err))
		return
	}
	defer file.Close()
	kind := files.KindOf(info.Name())
	if kind != "image" && kind != "pdf" {
		response.HandleError(c, errors.BadRequest("这个文件不能直接预览"))
		return
	}
	if info.Size() > maxRawBytes {
		response.HandleError(c, errors.TooLarge("文件过大，请下载后查看"))
		return
	}
	ctl.serve(c, info.Name(), info.ModTime(), file, true)
}

func (ctl *Controller) download(c *gin.Context) {
	ctl.sendDownload(c, []string{c.Query("path")})
}

func (ctl *Controller) downloadMany(c *gin.Context) {
	var body struct {
		Path  string   `json:"path"`
		Paths []string `json:"paths"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	paths := body.Paths
	if len(paths) == 0 && body.Path != "" {
		paths = []string{body.Path}
	}
	ctl.sendDownload(c, paths)
}

func (ctl *Controller) sendDownload(c *gin.Context, paths []string) {
	if len(paths) == 1 {
		file, info, err := ctl.hub.Open(c.Param("id"), paths[0])
		if err == nil {
			defer file.Close()
			ctl.serve(c, info.Name(), info.ModTime(), file, false)
			return
		}
		if err != ErrIsDir {
			response.HandleError(c, mapFile(err))
			return
		}
	}
	name := "远程文件.zip"
	if len(paths) == 1 {
		base := path.Base(strings.ReplaceAll(paths[0], "\\", "/"))
		if base != "" && base != "/" && base != "." {
			name = base + ".zip"
		}
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", contentDisposition("attachment", name))
	c.Status(http.StatusOK)
	if err := ctl.hub.WriteZip(c.Param("id"), paths, c.Writer); err != nil {
		slog.Warn("打包远程文件失败", "err", err.Error())
	}
}

func (ctl *Controller) mkdir(c *gin.Context) {
	var body struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.hub.Mkdir(c.Param("id"), body.Path, body.Name)
	if err != nil {
		response.HandleError(c, mapFile(err))
		return
	}
	response.SuccessResponse(c, response.OK(result))
}

func (ctl *Controller) rename(c *gin.Context) {
	var body struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.hub.Rename(c.Param("id"), body.Path, body.Name)
	if err != nil {
		response.HandleError(c, mapFile(err))
		return
	}
	response.SuccessResponse(c, response.OK(result))
}

func (ctl *Controller) remove(c *gin.Context) {
	var body struct {
		Paths []string `json:"paths"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		response.HandleError(c, errors.BadRequest("请求格式不正确"))
		return
	}
	result, err := ctl.hub.Delete(c.Param("id"), body.Paths)
	if err != nil {
		response.HandleError(c, mapFile(err))
		return
	}
	response.SuccessResponse(c, response.OK(result))
}

func (ctl *Controller) upload(c *gin.Context) {
	dir := strings.TrimSpace(c.Query("path"))
	if dir == "" {
		response.HandleError(c, errors.BadRequest("请先进入一个文件夹再上传"))
		return
	}
	reader, err := c.Request.MultipartReader()
	if err != nil {
		response.HandleError(c, errors.BadRequest("上传格式不正确"))
		return
	}
	saved := 0
	var total int64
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
			raw, readErr := io.ReadAll(io.LimitReader(part, 1024))
			part.Close()
			if readErr != nil || len(raw) > 1000 {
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
			n, saveErr := ctl.hub.SaveUpload(c.Param("id"), dir, name, part)
			part.Close()
			total += n
			if saveErr != nil {
				response.HandleError(c, mapFile(saveErr))
				return
			}
			saved++
			if saved > maxBatchPaths {
				response.HandleError(c, errors.BadRequest("一次上传的文件过多"))
				return
			}
		default:
			part.Close()
		}
	}
	if saved == 0 {
		response.HandleError(c, errors.BadRequest("没有选择文件"))
		return
	}
	response.SuccessResponse(c, response.OK(files.UploadResult{Dir: dir, Saved: saved, Bytes: total}))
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
	result, err := ctl.hub.OpenResume(c.Param("id"), request.Path, request.Name, request.Size)
	if err != nil {
		response.HandleError(c, mapFile(err))
		return
	}
	response.SuccessResponse(c, response.OK(result))
}

func (ctl *Controller) writeResume(c *gin.Context) {
	offset, err := strconv.ParseInt(c.Query("offset"), 10, 64)
	if err != nil || offset < 0 {
		response.HandleError(c, errors.BadRequest("上传位置不正确"))
		return
	}
	result, err := ctl.hub.WriteResume(c.Param("id"), c.Query("path"), c.Query("name"), offset, c.Request.Body)
	if err != nil {
		response.HandleError(c, mapFile(err))
		return
	}
	response.SuccessResponse(c, response.OK(result))
}

func (ctl *Controller) ws(c *gin.Context) {
	if !sameOrigin(c.Request) {
		response.HandleError(c, errors.Forbidden("不允许跨站连接终端"))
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
	cols, rows := clampSize(atoiDefault(c.Query("cols"), 0), atoiDefault(c.Query("rows"), 0))
	conn, err := remoteUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		slog.Warn("远程终端升级失败", "err", err.Error(), "session", sessionID)
		return
	}
	stdin, stdout, shell, err := sess.startShell(cols, rows)
	if err != nil {
		payload, _ := json.Marshal(map[string]any{"type": "error", "message": shellMessage(err)})
		_ = conn.WriteMessage(websocket.TextMessage, payload)
		_ = conn.Close()
		return
	}
	serveRemote(conn, sess, stdin, stdout, shell, cols, rows)
}

func serveRemote(conn *websocket.Conn, sess *live, stdin io.WriteCloser, stdout io.Reader, shell interface {
	Close() error
	WindowChange(int, int) error
}, cols, rows int) {
	defer func() {
		_ = stdin.Close()
		_ = shell.Close()
		sess.markShell(false)
		_ = conn.Close()
	}()
	var writeMu sync.Mutex
	write := func(kind int, data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
		return conn.WriteMessage(kind, data)
	}
	outputDone := make(chan struct{})
	go func() {
		defer close(outputDone)
		buf := make([]byte, 32*1024)
		for {
			n, err := stdout.Read(buf)
			if n > 0 {
				chunk := append([]byte(nil), buf[:n]...)
				if werr := write(websocket.BinaryMessage, chunk); werr != nil {
					return
				}
			}
			if err != nil {
				payload, _ := json.Marshal(map[string]any{"type": "exit", "reason": "exit"})
				_ = write(websocket.TextMessage, payload)
				return
			}
		}
	}()
	ready, _ := json.Marshal(map[string]any{"type": "ready", "sessionId": sess.id, "cols": cols, "rows": rows})
	_ = write(websocket.TextMessage, ready)
	conn.SetReadLimit(256 * 1024)
	refreshRead := func() error {
		return conn.SetReadDeadline(time.Now().Add(70 * time.Second))
	}
	_ = refreshRead()
	conn.SetPongHandler(func(string) error { return refreshRead() })
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-outputDone:
				return
			case <-ticker.C:
				writeMu.Lock()
				err := conn.WriteControl(websocket.PingMessage, []byte("p"), time.Now().Add(5*time.Second))
				writeMu.Unlock()
				if err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			break
		}
		_ = refreshRead()
		sess.Touch()
		switch kind {
		case websocket.BinaryMessage:
			if _, err := stdin.Write(data); err != nil {
				return
			}
		case websocket.TextMessage:
			var msg struct {
				Type string `json:"type"`
				Cols int    `json:"cols"`
				Rows int    `json:"rows"`
			}
			if json.Unmarshal(data, &msg) == nil && msg.Type == "resize" {
				cols, rows = clampSize(msg.Cols, msg.Rows)
				_ = shell.WindowChange(rows, cols)
			}
		}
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
	c.Header("Content-Type", files.MimeOf(name))
	c.Header("Content-Disposition", contentDisposition(disp, name))
	http.ServeContent(c.Writer, c.Request, name, mod, file)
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

func atoiDefault(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

func shellMessage(err error) string {
	mapped := mapFile(err)
	var app *errors.Error
	if stderrors.As(mapped, &app) && app.Message != "" && app.Message != "远程文件操作失败" {
		return app.Message
	}
	return "无法打开远程终端"
}

func mapFile(err error) error {
	switch {
	case err == nil:
		return nil
	case err == ErrDisabled:
		return errors.Forbidden(err.Error())
	case err == ErrNotFound:
		return errors.NotFound("会话不存在或已断开")
	case err == ErrBusy || err == ErrShellBusy || err == ErrExists:
		return errors.Conflict(err.Error())
	case err == ErrBadPath || err == ErrProtected || err == ErrNoSFTP || err == ErrIsDir:
		return errors.BadRequest(err.Error())
	case err == ErrTooLarge:
		return errors.TooLarge(err.Error())
	case err == ErrOffset:
		return errors.Conflict(err.Error())
	default:
		var app *errors.Error
		if stdAs(err, &app) {
			return err
		}
		if isNotExist(err) {
			return errors.NotFound("文件或文件夹不存在")
		}
		slog.Warn("远程文件操作失败", "err", err.Error())
		return errors.Unavailable("远程文件操作失败")
	}
}

func stdAs(err error, target **errors.Error) bool {
	return stderrors.As(err, target)
}

func isNotExist(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no such file") || strings.Contains(msg, "not exist")
}

func contentDisposition(kind, name string) string {
	if strings.TrimSpace(name) == "" {
		name = "download"
	}
	ext := path.Ext(name)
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
	if ext != "" {
		base += ext
	}
	return fmt.Sprintf(`%s; filename="%s"; filename*=UTF-8''%s`, kind, base, url.PathEscape(name))
}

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
