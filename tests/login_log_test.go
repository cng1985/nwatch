package tests

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/cng1985/nwatch/internal/platform/auth"
)

func TestLoginLogRecordsSuccessAndFailure(t *testing.T) {
	s := newTestServer(t)
	adminToken := login(t, s)
	failed := do(t, s, http.MethodPost, "/api/auth/login", "", map[string]string{
		"username": "admin", "password": "wrong-pass",
	})
	assertCode(t, failed, 401)

	rec := do(t, s, http.MethodGet, "/api/access/login-logs", adminToken, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "登录成功") || !strings.Contains(rec.Body.String(), "用户名或密码错误") {
		t.Fatalf("logs %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "wrong-pass") || strings.Contains(rec.Body.String(), "test-pass") {
		t.Fatalf("password leaked into login log: %s", rec.Body.String())
	}

	onlyFail := do(t, s, http.MethodGet, "/api/access/login-logs?result=fail&username=admin", adminToken, nil)
	if onlyFail.Code != 200 || strings.Contains(onlyFail.Body.String(), "登录成功") || !strings.Contains(onlyFail.Body.String(), "用户名或密码错误") {
		t.Fatalf("fail filter %d %s", onlyFail.Code, onlyFail.Body.String())
	}

	anon := do(t, s, http.MethodGet, "/api/access/login-logs", "", nil)
	assertCode(t, anon, 401)

	roles := do(t, s, http.MethodGet, "/api/access/roles", adminToken, nil)
	var listed struct {
		Data struct {
			Items []auth.RoleView `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(roles.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	var viewerID uint
	for _, role := range listed.Data.Items {
		if role.Key == auth.RoleViewer {
			viewerID = role.ID
		}
	}
	if viewerID == 0 {
		t.Fatal("missing viewer role")
	}
	created := do(t, s, http.MethodPost, "/api/access/users", adminToken, map[string]any{
		"username": "looker", "displayName": "查看", "password": "looker-pass", "roleIds": []uint{viewerID},
	})
	if created.Code != 200 {
		t.Fatalf("create viewer %d %s", created.Code, created.Body.String())
	}
	viewerToken := loginAs(t, s, "looker", "looker-pass")
	denied := do(t, s, http.MethodGet, "/api/access/login-logs", viewerToken, nil)
	assertCode(t, denied, 403)
}
