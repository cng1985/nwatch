package tests

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cng1985/nwatch/tests/sshfixture"
	"github.com/gorilla/websocket"
)

func TestRemotePasswordKeyAndFiles(t *testing.T) {
	dir := t.TempDir()
	const password = "pw-remote-9f3a"
	sshd, err := sshfixture.Start(sshfixture.Options{User: "alice", Password: password})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sshd.Close)

	s := newTestServer(t)
	token := login(t, s)
	rec := do(t, s, http.MethodPost, "/api/remote/hosts", token, map[string]any{
		"name": "测试机", "host": "127.0.0.1", "port": sshd.Port, "username": "alice",
		"authMode": "password", "password": password,
	})
	created := remoteData[map[string]any](t, rec)
	hostID := int(created["id"].(float64))
	if created["hasPassword"] != true || strings.Contains(rec.Body.String(), password) {
		t.Fatalf("host leaked password: %s", rec.Body.String())
	}

	rec = do(t, s, http.MethodPost, "/api/remote/sessions", token, map[string]any{"hostId": hostID})
	confirm := remoteData[map[string]any](t, rec)
	if confirm["status"] != "confirm" || confirm["fingerprint"] != sshd.Fingerprint || confirm["sessionId"] != nil {
		t.Fatalf("confirm %#v", confirm)
	}
	if strings.Contains(rec.Body.String(), password) {
		t.Fatal("confirm response contains the password")
	}

	rec = do(t, s, http.MethodPost, "/api/remote/sessions", token, map[string]any{
		"hostId": hostID, "password": "wrong-password", "acceptHostKey": true,
	})
	assertCode(t, rec, 400)
	rec = do(t, s, http.MethodGet, "/api/remote/hosts?q=alice", token, nil)
	listed := remoteData[[]map[string]any](t, rec)
	if len(listed) != 1 || listed[0]["hostKey"] != "" || strings.Contains(rec.Body.String(), password) {
		t.Fatalf("host key saved too early or leaked: %s", rec.Body.String())
	}

	rec = do(t, s, http.MethodPost, "/api/remote/sessions", token, map[string]any{
		"hostId": hostID, "acceptHostKey": true,
	})
	connected := remoteData[map[string]any](t, rec)
	if connected["status"] != "connected" || connected["ticket"] == "" || connected["sessionId"] == "" {
		t.Fatalf("connected %#v", connected)
	}
	sessionID := connected["sessionId"].(string)
	readRemoteBanner(t, s, connected["ticket"].(string))

	rec = do(t, s, http.MethodGet, "/api/remote/hosts?q=alice", token, nil)
	listed = remoteData[[]map[string]any](t, rec)
	if listed[0]["hostKey"] != sshd.Fingerprint {
		t.Fatalf("saved fingerprint %v want %s", listed[0]["hostKey"], sshd.Fingerprint)
	}

	rec = do(t, s, http.MethodGet, "/api/remote/sessions/"+sessionID+"/cwd", token, nil)
	cwd := remoteData[map[string]string](t, rec)
	if !strings.HasPrefix(cwd["path"], "/") {
		t.Fatalf("cwd %s", rec.Body.String())
	}
	rec = do(t, s, http.MethodGet, "/api/remote/sessions/"+sessionID+"/stats", token, nil)
	stats := remoteData[map[string]any](t, rec)
	if stats["memTotal"] == nil && stats["message"] == nil {
		t.Fatalf("stats %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), password) {
		t.Fatal("stats leaked the password")
	}

	rec = do(t, s, http.MethodGet, "/api/remote/sessions/"+sessionID+"/files/places", token, nil)
	places := remoteData[map[string]any](t, rec)
	if places["enabled"] != true {
		t.Fatalf("places %s", rec.Body.String())
	}
	uploadRemoteFile(t, s, token, sessionID, dir, "nested/说明.txt", "预览正文")
	if _, err := os.Stat(filepath.Join(dir, "nested", "说明.txt")); err != nil {
		t.Fatal(err)
	}
	uploadRemoteFile(t, s, token, sessionID, dir, "../escape.txt", "no")
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.txt")); !os.IsNotExist(err) {
		t.Fatalf("escaped upload: %v", err)
	}
	rec = do(t, s, http.MethodGet, "/api/remote/sessions/"+sessionID+"/files?path="+url.QueryEscape(dir), token, nil)
	if !strings.Contains(rec.Body.String(), "nested") {
		t.Fatalf("list %s", rec.Body.String())
	}
	filePath := filepath.Join(dir, "nested", "说明.txt")
	rec = do(t, s, http.MethodGet, "/api/remote/sessions/"+sessionID+"/files/preview?path="+url.QueryEscape(filePath), token, nil)
	if !strings.Contains(rec.Body.String(), "预览正文") {
		t.Fatalf("preview %s", rec.Body.String())
	}
	req := httptest.NewRequest(http.MethodGet, "/api/remote/sessions/"+sessionID+"/files/download?path="+url.QueryEscape(filePath), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	s.serve(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "预览正文") {
		t.Fatalf("download %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, s, http.MethodPost, "/api/remote/sessions/"+sessionID+"/files/upload/resume", token, map[string]any{
		"path": dir, "name": "parts.bin", "size": 11,
	})
	opened := remoteData[map[string]any](t, rec)
	if opened["offset"] != float64(0) || opened["done"] == true {
		t.Fatalf("open resume %#v", opened)
	}
	rec = putResume(t, s, token, sessionID, dir, "parts.bin", 0, "hello")
	remoteData[map[string]any](t, rec)
	rec = do(t, s, http.MethodPost, "/api/remote/sessions/"+sessionID+"/files/upload/resume", token, map[string]any{
		"path": dir, "name": "parts.bin", "size": 11,
	})
	opened = remoteData[map[string]any](t, rec)
	if opened["offset"] != float64(5) {
		t.Fatalf("resume offset %#v", opened)
	}
	rec = putResume(t, s, token, sessionID, dir, "parts.bin", 0, "xxxx")
	assertCode(t, rec, 409)
	rec = putResume(t, s, token, sessionID, dir, "parts.bin", 5, " world")
	finished := remoteData[map[string]any](t, rec)
	if finished["done"] != true {
		t.Fatalf("finish %#v", finished)
	}
	got, err := os.ReadFile(filepath.Join(dir, "parts.bin"))
	if err != nil || string(got) != "hello world" {
		t.Fatalf("%q %v", got, err)
	}
	rec = do(t, s, http.MethodGet, "/api/remote/sessions/"+sessionID+"/files?path="+url.QueryEscape(dir), token, nil)
	if strings.Contains(rec.Body.String(), "nwatch-part") {
		t.Fatalf("partial listed %s", rec.Body.String())
	}
	rec = do(t, s, http.MethodDelete, "/api/remote/sessions/"+sessionID, token, nil)
	remoteData[map[string]bool](t, rec)

	next := restartSSH(t, sshd, sshfixture.Options{Addr: sshd.Addr, User: "alice", Password: password})
	t.Cleanup(next.Close)
	rec = do(t, s, http.MethodPost, "/api/remote/sessions", token, map[string]any{"hostId": hostID})
	changed := remoteData[map[string]any](t, rec)
	if changed["status"] != "confirm" || changed["changed"] != true || changed["fingerprint"] != next.Fingerprint {
		t.Fatalf("changed key %#v", changed)
	}
	rec = do(t, s, http.MethodPost, "/api/remote/sessions", token, map[string]any{"hostId": hostID, "acceptHostKey": true})
	accepted := remoteData[map[string]any](t, rec)
	rec = do(t, s, http.MethodDelete, "/api/remote/sessions/"+accepted["sessionId"].(string), token, nil)
	remoteData[map[string]bool](t, rec)

	rec = do(t, s, http.MethodPost, "/api/remote/keys/generate", token, map[string]any{"name": "运维证书", "type": "ed25519"})
	key := remoteData[map[string]any](t, rec)
	keyID := int(key["id"].(float64))
	fingerprint := key["fingerprint"].(string)
	if strings.Contains(rec.Body.String(), "PRIVATE KEY") {
		t.Fatal("generate response contains the private key")
	}
	rec = do(t, s, http.MethodGet, "/api/remote/keys", token, nil)
	if strings.Contains(rec.Body.String(), "PRIVATE KEY") || !strings.Contains(rec.Body.String(), fingerprint) {
		t.Fatalf("key list %s", rec.Body.String())
	}
	rec = do(t, s, http.MethodPost, "/api/remote/keys/"+strconv.Itoa(keyID)+"/export", token, map[string]any{})
	exported := remoteData[map[string]string](t, rec)
	if !strings.Contains(exported["privateKey"], "OPENSSH PRIVATE KEY") {
		t.Fatalf("export %s", rec.Body.String())
	}

	keyServer, err := sshfixture.Start(sshfixture.Options{User: "ops", Authorized: map[string]bool{fingerprint: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(keyServer.Close)
	rec = do(t, s, http.MethodPost, "/api/remote/hosts", token, map[string]any{
		"name": "证书机", "host": "127.0.0.1", "port": keyServer.Port, "username": "ops",
		"authMode": "key", "keyId": keyID,
	})
	keyHost := remoteData[map[string]any](t, rec)
	rec = do(t, s, http.MethodPost, "/api/remote/sessions", token, map[string]any{
		"hostId": keyHost["id"], "acceptHostKey": true,
	})
	keyed := remoteData[map[string]any](t, rec)
	if keyed["status"] != "connected" {
		t.Fatalf("key login %#v", keyed)
	}
	rec = do(t, s, http.MethodDelete, "/api/remote/keys/"+strconv.Itoa(keyID), token, nil)
	assertCode(t, rec, 409)
	rec = do(t, s, http.MethodDelete, "/api/remote/hosts/"+strconv.Itoa(int(keyHost["id"].(float64))), token, nil)
	remoteData[map[string]bool](t, rec)
	rec = do(t, s, http.MethodDelete, "/api/remote/keys/"+strconv.Itoa(keyID), token, nil)
	remoteData[map[string]bool](t, rec)
}

func putResume(t *testing.T, s *testServer, token, sessionID, dir, name string, offset int, body string) *httptest.ResponseRecorder {
	t.Helper()
	query := url.Values{}
	query.Set("path", dir)
	query.Set("name", name)
	query.Set("offset", strconv.Itoa(offset))
	req := httptest.NewRequest(http.MethodPut, "/api/remote/sessions/"+sessionID+"/files/upload/resume?"+query.Encode(), strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/octet-stream")
	rec := httptest.NewRecorder()
	s.serve(rec, req)
	return rec
}

func uploadRemoteFile(t *testing.T, s *testServer, token, sessionID, dir, name, content string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("relative", name); err != nil {
		t.Fatal(err)
	}
	part, err := writer.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/remote/sessions/"+sessionID+"/files/upload?path="+url.QueryEscape(dir), &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	s.serve(rec, req)
	if strings.Contains(name, "..") {
		assertCode(t, rec, 400)
		return
	}
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"saved":1`) {
		t.Fatalf("upload %s %d %s", name, rec.Code, rec.Body.String())
	}
}

func readRemoteBanner(t *testing.T, s *testServer, ticket string) {
	t.Helper()
	srv := httptest.NewServer(s.engine)
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/remote/ws?ticket=" + url.QueryEscape(ticket)
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	for i := 0; i < 6; i++ {
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "nwatch-ssh-fixture") {
			return
		}
	}
	t.Fatal("terminal banner missing")
}

func restartSSH(t *testing.T, old *sshfixture.Server, opts sshfixture.Options) *sshfixture.Server {
	t.Helper()
	old.Close()
	var last error
	for i := 0; i < 20; i++ {
		next, err := sshfixture.Start(opts)
		if err == nil {
			return next
		}
		last = err
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal(last)
	return nil
}

func remoteData[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var body struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data T      `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("parse %d %s: %v", rec.Code, rec.Body.String(), err)
	}
	if rec.Code != 200 || body.Code != 200 {
		t.Fatalf("want code 200 got http=%d code=%d msg=%s body=%s", rec.Code, body.Code, body.Msg, rec.Body.String())
	}
	return body.Data
}
