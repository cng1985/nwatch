package tests

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/cng1985/nwatch/internal/platform/auth"
)

func TestDesktopHostsStaySecretAndRejectClosedPort(t *testing.T) {
	s := newTestServer(t)
	token := login(t, s)
	const password = "pw-desktop-9f3a"
	rec := do(t, s, http.MethodPost, "/api/desktop/hosts", token, map[string]any{
		"name": "办公机", "host": "127.0.0.1", "port": 1, "username": "administrator",
		"domain": "CORP", "password": password,
	})
	created := remoteData[map[string]any](t, rec)
	if created["hasPassword"] != true || created["domain"] != "CORP" || strings.Contains(rec.Body.String(), password) {
		t.Fatalf("host leaked password: %s", rec.Body.String())
	}
	hostID := int(created["id"].(float64))

	rec = do(t, s, http.MethodPut, "/api/desktop/hosts/"+itoa(hostID), token, map[string]any{
		"name": "办公机", "host": "127.0.0.1", "port": 1, "username": "administrator", "domain": "CORP",
	})
	updated := remoteData[map[string]any](t, rec)
	if updated["hasPassword"] != true || strings.Contains(rec.Body.String(), password) {
		t.Fatalf("update dropped or leaked password: %s", rec.Body.String())
	}

	rec = do(t, s, http.MethodGet, "/api/desktop/hosts/export", token, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), password) || !strings.Contains(rec.Body.String(), "办公机") {
		t.Fatalf("export %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, s, http.MethodPost, "/api/desktop/hosts/import", token, map[string]any{
		"version": 1,
		"hosts": []map[string]any{{
			"name": "另一台", "host": "192.0.2.20", "port": 3389, "username": "ops", "password": "other-secret",
		}},
	})
	imported := remoteData[map[string]any](t, rec)
	if imported["created"] != float64(1) || strings.Contains(rec.Body.String(), "other-secret") {
		t.Fatalf("import %s", rec.Body.String())
	}
	rec = do(t, s, http.MethodGet, "/api/desktop/hosts?q=另一台", token, nil)
	listed := remoteData[[]map[string]any](t, rec)
	if len(listed) != 1 || listed[0]["hasPassword"] != true || strings.Contains(rec.Body.String(), "other-secret") {
		t.Fatalf("list leaked %s", rec.Body.String())
	}

	rec = do(t, s, http.MethodPost, "/api/desktop/sessions", token, map[string]any{
		"hostId": hostID, "width": 1280, "height": 720,
	})
	assertCode(t, rec, 503)
	if strings.Contains(rec.Body.String(), password) {
		t.Fatal("connect error leaked the password")
	}

	rec = do(t, s, http.MethodGet, "/api/desktop", token, nil)
	info := remoteData[map[string]any](t, rec)
	if info["enabled"] != true {
		t.Fatalf("info %s", rec.Body.String())
	}
}

func TestDesktopTransferNeedsUsePermission(t *testing.T) {
	s := newTestServer(t)
	admin := login(t, s)
	rec := do(t, s, http.MethodGet, "/api/desktop", admin, nil)
	info := remoteData[map[string]any](t, rec)
	if info["clipboard"] != true || info["fileTransfer"] != true || info["maxUploadMB"] != float64(2048) {
		t.Fatalf("info %s", rec.Body.String())
	}

	rec = do(t, s, http.MethodGet, "/api/access/roles", admin, nil)
	var roles struct {
		Data struct {
			Items []auth.RoleView `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &roles); err != nil {
		t.Fatal(err)
	}
	var viewerID uint
	for _, role := range roles.Data.Items {
		if role.Key == auth.RoleViewer {
			viewerID = role.ID
		}
	}
	rec = do(t, s, http.MethodPost, "/api/access/users", admin, map[string]any{
		"username": "audit", "displayName": "审计", "password": "audit-pass", "roleIds": []uint{viewerID},
	})
	assertCode(t, rec, 200)
	viewer := loginAs(t, s, "audit", "audit-pass")

	// 只读角色能看主机，但不能上传、下载。
	const missing = "/api/desktop/sessions/0123456789abcdef0123456789abcdef"
	calls := []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, missing + "/uploads", map[string]any{}},
		{http.MethodPut, missing + "/uploads/abc?path=a.txt", map[string]any{}},
		{http.MethodPost, missing + "/uploads/abc/commit", map[string]any{}},
		{http.MethodDelete, missing + "/uploads/abc", nil},
		{http.MethodPost, missing + "/download", map[string]any{}},
	}
	for _, call := range calls {
		assertCode(t, do(t, s, call.method, call.path, viewer, call.body), 403)
		assertCode(t, do(t, s, call.method, call.path, "", call.body), 401)
	}
	// 管理员有权限，会话不存在时按不存在回答。取消一批不存在的上传没有副作用。
	for _, call := range calls {
		want := 404
		if call.method == http.MethodDelete {
			want = 200
		}
		assertCode(t, do(t, s, call.method, call.path, admin, call.body), want)
	}

	// 下载地址不带登录，只认一次性票据。
	rec = do(t, s, http.MethodGet, "/api/desktop/download?ticket=nope", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("download without a ticket: %d %s", rec.Code, rec.Body.String())
	}
}

func TestDesktopCanBeDisabled(t *testing.T) {
	s := newTestServerWithOptions(t, testOptions{desktopDisabled: true})
	token := login(t, s)
	rec := do(t, s, http.MethodPost, "/api/desktop/hosts", token, map[string]any{
		"name": "办公机", "host": "127.0.0.1", "username": "administrator", "password": "secret",
	})
	created := remoteData[map[string]any](t, rec)
	rec = do(t, s, http.MethodPost, "/api/desktop/sessions", token, map[string]any{"hostId": created["id"]})
	assertCode(t, rec, 403)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [16]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
