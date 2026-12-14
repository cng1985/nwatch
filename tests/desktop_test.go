package tests

import (
	"net/http"
	"strings"
	"testing"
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
