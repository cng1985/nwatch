package desktop

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

type clipScreen struct {
	*fakeScreen
	clip *clipEngine
}

func (c *clipScreen) Clipboard() Clipboard { return c.clip }

func (c *clipScreen) Close() {
	c.fakeScreen.Close()
	c.clip.Close()
}

type transferRig struct {
	t      *testing.T
	hub    *Hub
	peer   *fakePeer
	srv    *httptest.Server
	id     string
	ticket string
	base   string
	target Target
}

func newTransferRig(t *testing.T, opts Options) *transferRig {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "desktop.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&Host{}); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	secret := []byte("test-secret")
	sealed, err := seal(secret, "pw-desktop")
	if err != nil {
		t.Fatal(err)
	}
	host := Host{Name: "办公机", Address: "10.0.0.8", Port: 3389, Username: "administrator", PasswordEnc: sealed}
	if err := repo.SaveHost(&host); err != nil {
		t.Fatal(err)
	}
	rig := &transferRig{t: t, base: filepath.Join(t.TempDir(), "transfer")}
	opts.Enabled = true
	opts.IdleTimeout = time.Minute
	opts.MaxLifetime = time.Hour
	opts.MaxSessions = 2
	opts.TransferDir = rig.base
	engine, peer := newPeer(t, opts.Clipboard, opts.FileTransfer)
	rig.peer = peer
	rig.hub = NewHubWithDialer(opts, repo, secret, dialFunc(func(_ context.Context, target Target) (Screen, error) {
		rig.target = target
		return &clipScreen{fakeScreen: newFakeScreen(32, 32), clip: engine}, nil
	}))
	t.Cleanup(rig.hub.Close)
	rig.id, rig.ticket, err = rig.hub.Open(context.Background(), host, "admin", "", 32, 32)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	ctl := NewController(NewResource(rig.hub), rig.hub)
	// 这里不带登录，直接挂处理函数。权限在 tests/desktop_test.go 里验证。
	api := router.Group("/api")
	api.POST("/desktop/sessions/:id/ticket", ctl.ticket)
	api.POST("/desktop/sessions/:id/uploads", ctl.beginUpload)
	api.PUT("/desktop/sessions/:id/uploads/:batch", ctl.writeUpload)
	api.POST("/desktop/sessions/:id/uploads/:batch/commit", ctl.commitUpload)
	api.DELETE("/desktop/sessions/:id/uploads/:batch", ctl.cancelUpload)
	api.POST("/desktop/sessions/:id/download", ctl.downloadTicket)
	api.GET("/desktop/download", ctl.download)
	api.GET("/desktop/ws", ctl.ws)
	rig.srv = httptest.NewServer(router)
	t.Cleanup(rig.srv.Close)
	return rig
}

// call 发一个请求，返回应用码和 data。
func (r *transferRig) call(method, path string, body []byte) (int, map[string]any) {
	r.t.Helper()
	req, err := http.NewRequest(method, r.srv.URL+path, bytes.NewReader(body))
	if err != nil {
		r.t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer res.Body.Close()
	var out struct {
		Code int            `json:"code"`
		Msg  string         `json:"msg"`
		Data map[string]any `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		r.t.Fatalf("%s %s: %v", method, path, err)
	}
	if out.Data == nil {
		out.Data = map[string]any{"msg": out.Msg}
	}
	return out.Code, out.Data
}

func (r *transferRig) put(batch, rel string, offset int, body []byte, extra string) (int, map[string]any) {
	q := url.Values{"path": {rel}, "offset": {strconv.Itoa(offset)}}
	return r.call(http.MethodPut, "/api/desktop/sessions/"+r.id+"/uploads/"+batch+"?"+q.Encode()+extra, body)
}

func (r *transferRig) ws() *websocket.Conn {
	r.t.Helper()
	wsURL := "ws" + strings.TrimPrefix(r.srv.URL, "http") + "/api/desktop/ws?ticket=" + r.ticket
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { conn.Close() })
	return conn
}

// nextText 读到下一条指定类型的文字消息。画面帧跳过。
func nextText(t *testing.T, conn *websocket.Conn, kind string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(deadline)
		mt, payload, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("waiting for %s: %v", kind, err)
		}
		if mt != websocket.TextMessage {
			continue
		}
		var msg map[string]any
		if json.Unmarshal(payload, &msg) == nil && msg["type"] == kind {
			return msg
		}
	}
	t.Fatalf("no %s message", kind)
	return nil
}

func TestUploadGoesToRemoteClipboard(t *testing.T) {
	rig := newTransferRig(t, Options{Clipboard: true, FileTransfer: true, MaxUpload: 1 << 20})
	if !rig.target.ClipText || !rig.target.ClipFiles {
		t.Fatalf("dial target %+v", rig.target)
	}
	if code, _ := rig.call(http.MethodPost, "/api/desktop/sessions/"+rig.id+"/uploads", nil); code != 409 {
		t.Fatalf("upload before the clipboard is ready: code %d", code)
	}
	rig.peer.hello(peerCaps)

	code, data := rig.call(http.MethodPost, "/api/desktop/sessions/"+rig.id+"/uploads", nil)
	if code != 200 {
		t.Fatalf("begin upload: %d %v", code, data)
	}
	batch := data["batch"].(string)
	big := make([]byte, 300000)
	for i := range big {
		big[i] = byte(i % 253)
	}
	if code, data := rig.put(batch, "资料/a.txt", 0, []byte("hello"), ""); code != 200 || data["size"] != float64(5) {
		t.Fatalf("put a.txt: %d %v", code, data)
	}
	if code, _ := rig.put(batch, "资料/big.bin", 0, big[:200000], ""); code != 200 {
		t.Fatalf("put first part: %d", code)
	}
	if code, _ := rig.put(batch, "资料/big.bin", 5, big[200000:], ""); code != 409 {
		t.Fatalf("a part at the wrong position: code %d", code)
	}
	if code, data := rig.put(batch, "资料/big.bin", 200000, big[200000:], ""); code != 200 || data["size"] != float64(len(big)) {
		t.Fatalf("put second part: %d %v", code, data)
	}
	if code, _ := rig.put(batch, "资料/空目录", 0, nil, "&dir=1"); code != 200 {
		t.Fatalf("make folder: %d", code)
	}
	if code, _ := rig.put(batch, "../etc/passwd", 0, []byte("x"), ""); code != 400 {
		t.Fatalf("path outside the batch: code %d", code)
	}
	if code, _ := rig.put(batch, "too-big.bin", 0, make([]byte, 1<<20+1), ""); code != 413 {
		t.Fatalf("oversized file: code %d", code)
	}
	if code, _ := rig.put("nope", "a.txt", 0, []byte("x"), ""); code != 400 {
		t.Fatalf("unknown batch: code %d", code)
	}

	type result struct {
		code int
		data map[string]any
	}
	done := make(chan result, 1)
	go func() {
		code, data := rig.call(http.MethodPost, "/api/desktop/sessions/"+rig.id+"/uploads/"+batch+"/commit", nil)
		done <- result{code, data}
	}()
	_, list := rig.peer.expect(cbFormatList)
	formats := parseFormatList(list, true, false)
	if len(formats) != 1 || formats[0].name != clipFileListName {
		t.Fatalf("format list %+v", formats)
	}
	rig.peer.send(cbFormatListResponse, cbResponseOK, nil)
	res := <-done
	if res.code != 200 || res.data["count"] != float64(4) || res.data["files"] != float64(2) || res.data["size"] != float64(len(big)+5) {
		t.Fatalf("commit: %d %v", res.code, res.data)
	}
	if code, _ := rig.put(batch, "late.txt", 0, []byte("x"), ""); code != 400 {
		t.Fatalf("writing after commit: code %d", code)
	}

	rig.peer.send(cbFormatDataRequest, 0, u32(formats[0].id))
	_, body := rig.peer.expect(cbFormatDataResponse)
	files := decodeFileList(body)
	names := make([]string, 0, len(files))
	index := -1
	for i, f := range files {
		names = append(names, f.Name)
		if f.Name == `资料\big.bin` {
			index = i
		}
	}
	if strings.Join(names, "|") != `资料|资料\a.txt|资料\big.bin|资料\空目录` {
		t.Fatalf("remote sees %v", names)
	}
	var back []byte
	for off := 0; off < len(big); {
		req := make([]byte, 24)
		binary.LittleEndian.PutUint32(req[0:], 3)
		binary.LittleEndian.PutUint32(req[4:], uint32(index))
		binary.LittleEndian.PutUint32(req[8:], fileContentsRange)
		binary.LittleEndian.PutUint32(req[12:], uint32(off))
		binary.LittleEndian.PutUint32(req[20:], 65536)
		rig.peer.send(cbFileContentsRequest, 0, req)
		flags, part := rig.peer.expect(cbFileContentsResponse)
		if flags&cbResponseOK == 0 || len(part) <= 4 {
			t.Fatalf("read at %d failed", off)
		}
		back = append(back, part[4:]...)
		off += len(part) - 4
	}
	if !bytes.Equal(back, big) {
		t.Fatal("uploaded content changed on the way")
	}

	staged := filepath.Join(rig.base, rig.id, batch)
	if _, err := os.Stat(staged); err != nil {
		t.Fatalf("staged files are gone too early: %v", err)
	}
	rig.peer.send(cbFormatList, 0, nil)
	rig.peer.expect(cbFormatListResponse)
	if !waitFor(func() bool { _, err := os.Stat(staged); return os.IsNotExist(err) }) {
		t.Fatal("staged files were kept after the remote replaced its clipboard")
	}
}

func TestDownloadFromRemoteClipboard(t *testing.T) {
	rig := newTransferRig(t, Options{Clipboard: true, FileTransfer: true})
	rig.peer.hello(peerCaps)
	conn := rig.ws()
	ready := nextText(t, conn, "ready")
	if ready["clipboard"] != true || ready["files"] != true {
		t.Fatalf("ready %v", ready)
	}

	if code, _ := rig.call(http.MethodPost, "/api/desktop/sessions/"+rig.id+"/download", []byte(`{}`)); code != 400 {
		t.Fatalf("download with nothing copied: code %d", code)
	}

	one := bytes.Repeat([]byte("一月"), 60000)
	two := []byte("readme")
	contents := map[uint32][]byte{1: one, 3: two}
	remote := []ClipFile{
		{Name: "报表", Dir: true},
		{Name: `报表\一月.txt`, Size: int64(len(one))},
		{Name: `报表\空`, Dir: true},
		{Name: "说明.txt", Size: int64(len(two))},
		{Name: `..\evil.txt`, Size: 3},
	}
	rig.peer.send(cbFormatList, 0, append(u32(0xC321), utf16Bytes(clipFileListName, true)...))
	rig.peer.expect(cbFormatListResponse)
	rig.peer.expect(cbFormatDataRequest)
	rig.peer.send(cbFormatDataResponse, cbResponseOK, encodeFileList(remote))
	msg := nextText(t, conn, "files")
	items := msg["items"].([]any)
	if msg["count"] != float64(3) || len(items) != 3 {
		t.Fatalf("files message %v", msg)
	}
	first := items[0].(map[string]any)
	if first["name"] != "报表" || first["dir"] != true || first["size"] != float64(len(one)) {
		t.Fatalf("first item %v", first)
	}

	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case raw := <-rig.peer.in:
				if binary.LittleEndian.Uint16(raw) != cbFileContentsRequest {
					continue
				}
				req := raw[8:]
				stream := binary.LittleEndian.Uint32(req[0:])
				data, ok := contents[binary.LittleEndian.Uint32(req[4:])]
				if !ok {
					rig.peer.send(cbFileContentsResponse, cbResponseFail, u32(stream))
					continue
				}
				// 这台「远程电脑」一次最多给 100KB，要得更多就拒绝。下载要自己改成小段。
				if binary.LittleEndian.Uint32(req[20:]) > 100<<10 {
					rig.peer.send(cbFileContentsResponse, cbResponseFail, u32(stream))
					continue
				}
				off := int(binary.LittleEndian.Uint32(req[12:]))
				end := off + int(binary.LittleEndian.Uint32(req[20:]))
				if end > len(data) {
					end = len(data)
				}
				rig.peer.send(cbFileContentsResponse, cbResponseOK, append(u32(stream), data[off:end]...))
			}
		}
	}()

	fetch := func(body string) (*http.Response, []byte) {
		code, data := rig.call(http.MethodPost, "/api/desktop/sessions/"+rig.id+"/download", []byte(body))
		if code != 200 {
			t.Fatalf("download ticket: %d %v", code, data)
		}
		ticket := data["ticket"].(string)
		res, err := http.Get(rig.srv.URL + "/api/desktop/download?ticket=" + ticket)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		again, err := http.Get(rig.srv.URL + "/api/desktop/download?ticket=" + ticket)
		if err != nil {
			t.Fatal(err)
		}
		again.Body.Close()
		if again.StatusCode != http.StatusUnauthorized {
			t.Fatalf("a download ticket worked twice: %d", again.StatusCode)
		}
		return res, raw
	}

	res, raw := fetch(`{"index":3}`)
	if res.StatusCode != 200 || string(raw) != "readme" || res.Header.Get("Content-Length") != "6" {
		t.Fatalf("single file: %d %q", res.StatusCode, raw)
	}
	if disp := res.Header.Get("Content-Disposition"); !strings.Contains(disp, url.PathEscape("说明.txt")) {
		t.Fatalf("disposition %q", disp)
	}

	res, raw = fetch(`{}`)
	if res.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("content type %q", res.Header.Get("Content-Type"))
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(rc)
		rc.Close()
		got[f.Name] = string(data)
	}
	if len(got) != 4 || got["报表/一月.txt"] != string(one) || got["说明.txt"] != "readme" {
		t.Fatalf("zip entries %v", keys(got))
	}
	if _, ok := got["报表/空/"]; !ok {
		t.Fatalf("empty folder is missing: %v", keys(got))
	}
	for name := range got {
		if strings.Contains(name, "..") {
			t.Fatalf("zip carries a path outside the folder: %q", name)
		}
	}

	res, raw = fetch(`{"index":0}`)
	if disp := res.Header.Get("Content-Disposition"); !strings.Contains(disp, url.PathEscape("报表.zip")) {
		t.Fatalf("folder download name %q", disp)
	}
	zr, err = zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(zr.File) != 3 {
		t.Fatalf("folder zip: %v, %d entries", err, len(zr.File))
	}

	// 画面的票据不能拿来下载，下载的票据也不能拿来接画面。
	code, data := rig.call(http.MethodPost, "/api/desktop/sessions/"+rig.id+"/ticket", []byte(`{}`))
	if code != 200 {
		t.Fatal("ws ticket")
	}
	wrong, _ := http.Get(rig.srv.URL + "/api/desktop/download?ticket=" + data["ticket"].(string))
	wrong.Body.Close()
	if wrong.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a screen ticket was accepted for download: %d", wrong.StatusCode)
	}
	_, data = rig.call(http.MethodPost, "/api/desktop/sessions/"+rig.id+"/download", []byte(`{}`))
	if _, err := rig.hub.Redeem(data["ticket"].(string)); err == nil {
		t.Fatal("a download ticket was accepted for the screen")
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestClipboardTextOverSocket(t *testing.T) {
	rig := newTransferRig(t, Options{Clipboard: true})
	if !rig.target.ClipText || rig.target.ClipFiles {
		t.Fatalf("dial target %+v", rig.target)
	}
	rig.peer.hello(peerCaps)
	conn := rig.ws()
	ready := nextText(t, conn, "ready")
	if ready["clipboard"] != true || ready["files"] != false {
		t.Fatalf("ready %v", ready)
	}
	if err := conn.WriteJSON(map[string]any{"type": "clip", "text": "从页面来"}); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteJSON(map[string]any{"type": "key", "code": 0x2F, "down": true}); err != nil {
		t.Fatal(err)
	}
	rig.peer.expect(cbFormatList)
	screen := rig.hub.sessions[rig.id].screen.(*clipScreen)
	screen.mu.Lock()
	early := len(screen.keys)
	screen.mu.Unlock()
	if early != 0 {
		t.Fatal("the paste key went out before the remote accepted the text")
	}
	rig.peer.send(cbFormatListResponse, cbResponseOK, nil)
	waitUntil(t, func() bool {
		screen.mu.Lock()
		defer screen.mu.Unlock()
		return len(screen.keys) == 1
	})
	rig.peer.send(cbFormatDataRequest, 0, u32(cfUnicodeText))
	_, body := rig.peer.expect(cbFormatDataResponse)
	if utf16Text(body) != "从页面来" {
		t.Fatalf("remote got %q", utf16Text(body))
	}

	rig.peer.send(cbFormatList, 0, append(u32(cfUnicodeText), 0, 0))
	rig.peer.expect(cbFormatListResponse)
	rig.peer.expect(cbFormatDataRequest)
	rig.peer.send(cbFormatDataResponse, cbResponseOK, utf16Bytes("从远程来", true))
	if msg := nextText(t, conn, "clip"); msg["text"] != "从远程来" {
		t.Fatalf("clip message %v", msg)
	}

	if code, _ := rig.call(http.MethodPost, "/api/desktop/sessions/"+rig.id+"/uploads", nil); code != 403 {
		t.Fatalf("upload with file transfer off: code %d", code)
	}
	if code, _ := rig.call(http.MethodPost, "/api/desktop/sessions/"+rig.id+"/download", []byte(`{}`)); code != 403 {
		t.Fatalf("download with file transfer off: code %d", code)
	}
}

func TestSessionCloseRemovesStagedFiles(t *testing.T) {
	rig := newTransferRig(t, Options{Clipboard: true, FileTransfer: true})
	rig.peer.hello(peerCaps)
	_, data := rig.call(http.MethodPost, "/api/desktop/sessions/"+rig.id+"/uploads", nil)
	batch := data["batch"].(string)
	if code, _ := rig.put(batch, "a.txt", 0, []byte("x"), ""); code != 200 {
		t.Fatal("put")
	}
	dir := filepath.Join(rig.base, rig.id)
	if _, err := os.Stat(filepath.Join(dir, batch, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if code, _ := rig.call(http.MethodDelete, "/api/desktop/sessions/"+rig.id+"/uploads/"+batch, nil); code != 200 {
		t.Fatal("cancel")
	}
	if _, err := os.Stat(filepath.Join(dir, batch)); !os.IsNotExist(err) {
		t.Fatal("a cancelled upload left files behind")
	}
	_, data = rig.call(http.MethodPost, "/api/desktop/sessions/"+rig.id+"/uploads", nil)
	batch = data["batch"].(string)
	rig.put(batch, "b.txt", 0, []byte("y"), "")
	if err := rig.hub.CloseSession(rig.id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("closing the session left staged files behind")
	}
}

func TestStagedUploadsHaveACeiling(t *testing.T) {
	rig := newTransferRig(t, Options{Clipboard: true, FileTransfer: true, MaxUpload: 1 << 20})
	rig.peer.hello(peerCaps)
	_, data := rig.call(http.MethodPost, "/api/desktop/sessions/"+rig.id+"/uploads", nil)
	batch := data["batch"].(string)
	block := make([]byte, 1<<20)
	for i := 0; i < stagedFactor; i++ {
		if code, _ := rig.put(batch, "part"+strconv.Itoa(i)+".bin", 0, block, ""); code != 200 {
			t.Fatalf("file %d: code %d", i, code)
		}
	}
	if code, data := rig.put(batch, "one-more.bin", 0, []byte("x"), ""); code != 413 {
		t.Fatalf("writing past the session ceiling: %d %v", code, data)
	}
	// 重传同一个文件不算新增，取消这一批之后空间要还回来。
	if code, _ := rig.put(batch, "part0.bin", 0, block, ""); code != 200 {
		t.Fatalf("rewriting a staged file: code %d", code)
	}
	rig.call(http.MethodDelete, "/api/desktop/sessions/"+rig.id+"/uploads/"+batch, nil)
	_, data = rig.call(http.MethodPost, "/api/desktop/sessions/"+rig.id+"/uploads", nil)
	if code, _ := rig.put(data["batch"].(string), "again.bin", 0, block, ""); code != 200 {
		t.Fatalf("space was not returned after cancel: code %d", code)
	}
}
