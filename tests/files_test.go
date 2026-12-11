package tests

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cng1985/nwatch/internal/platform/auth"
)

func TestFilesAPI(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	s := newTestServerWithOptions(t, testOptions{filesRoots: []string{root}})
	token := login(t, s)

	rec := do(t, s, http.MethodGet, "/api/files/places", token, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"enabled":true`) {
		t.Fatalf("places %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, s, http.MethodGet, "/api/files?path="+urlPath(outside), token, nil)
	assertCode(t, rec, 403)
	rec = do(t, s, http.MethodPost, "/api/files/mkdir", token, map[string]string{"path": root, "name": "docs"})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "docs") {
		t.Fatalf("mkdir %d %s", rec.Code, rec.Body.String())
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "docs/说明.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, "预览正文"); err != nil {
		t.Fatal(err)
	}
	part, err = writer.CreateFormFile("file", "../escape.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(part, "no")
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/files/upload?path="+urlPath(root), &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	s.serve(rec, req)
	assertCode(t, rec, 400)
	if _, err := os.Stat(filepath.Join(root, "docs", "说明.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "escape.txt")); !os.IsNotExist(err) {
		t.Fatalf("escaped upload: %v", err)
	}

	body.Reset()
	writer = multipart.NewWriter(&body)
	part, err = writer.CreateFormFile("file", "docs/说明.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, "预览正文"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/files/upload?path="+urlPath(root), &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	s.serve(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"saved":1`) {
		t.Fatalf("upload %d %s", rec.Code, rec.Body.String())
	}

	rec = do(t, s, http.MethodGet, "/api/files/preview?path="+urlPath(filepath.Join(root, "docs", "说明.txt")), token, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "预览正文") {
		t.Fatalf("preview %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, s, http.MethodGet, "/api/files/download?path="+urlPath(filepath.Join(root, "docs", "说明.txt")), token, nil)
	if rec.Code != 200 || rec.Body.String() != "预览正文" {
		t.Fatalf("download %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "filename*") {
		t.Fatal(rec.Header().Get("Content-Disposition"))
	}

	rec = do(t, s, http.MethodGet, "/api/files/download?path="+urlPath(filepath.Join(root, "docs")), token, nil)
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "zip") {
		t.Fatalf("zip %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range zr.File {
		if strings.HasSuffix(item.Name, "说明.txt") {
			found = true
		}
	}
	if !found {
		t.Fatal("zip missing file")
	}

	rec = do(t, s, http.MethodGet, "/api/access/roles", token, nil)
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
	rec = do(t, s, http.MethodPost, "/api/access/users", token, map[string]any{
		"username": "reader", "displayName": "只读", "password": "reader-pass", "roleIds": []uint{viewerID},
	})
	if rec.Code != 200 {
		t.Fatalf("user %d %s", rec.Code, rec.Body.String())
	}
	viewer := loginAs(t, s, "reader", "reader-pass")
	rec = do(t, s, http.MethodGet, "/api/files?path="+urlPath(root), viewer, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "docs") {
		t.Fatalf("viewer list %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, s, http.MethodPost, "/api/files/mkdir", viewer, map[string]string{"path": root, "name": "nope"})
	assertCode(t, rec, 403)

	off := newTestServerWithOptions(t, testOptions{filesDisabled: true})
	offToken := login(t, off)
	rec = do(t, off, http.MethodGet, "/api/files/places", offToken, nil)
	if !strings.Contains(rec.Body.String(), `"enabled":false`) {
		t.Fatalf("disabled places %s", rec.Body.String())
	}
	rec = do(t, off, http.MethodGet, "/api/files?path="+urlPath(root), offToken, nil)
	assertCode(t, rec, 403)
}

func urlPath(path string) string {
	return url.QueryEscape(path)
}
