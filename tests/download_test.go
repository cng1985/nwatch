package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDownloadHTTPTask(t *testing.T) {
	s := newTestServer(t)
	token := login(t, s)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="note.txt"`)
		_, _ = w.Write([]byte("offline-ok"))
	}))
	defer upstream.Close()

	rec := do(t, s, http.MethodPost, "/api/downloads", token, map[string]string{
		"url": "ftp://alice:secret@127.0.0.1:1/a.bin", "name": "密码任务",
	})
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("redact %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Data struct {
			ID     uint   `json:"id"`
			Source string `json:"source"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Data.ID == 0 || !strings.Contains(created.Data.Source, "alice@") {
		t.Fatalf("%+v", created.Data)
	}
	rec = do(t, s, http.MethodDelete, "/api/downloads/"+strconv.FormatUint(uint64(created.Data.ID), 10), token, nil)
	if rec.Code != 200 {
		t.Fatalf("delete ftp %d %s", rec.Code, rec.Body.String())
	}

	rec = do(t, s, http.MethodPost, "/api/downloads", token, map[string]string{"url": "file:///tmp/x"})
	assertCode(t, rec, 400)

	rec = do(t, s, http.MethodPost, "/api/downloads", token, map[string]string{"url": upstream.URL + "/note.txt"})
	if rec.Code != 200 {
		t.Fatalf("create %d %s", rec.Code, rec.Body.String())
	}
	var httpTask struct {
		Data struct {
			ID uint `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &httpTask); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(8 * time.Second)
	var done bool
	for time.Now().Before(deadline) {
		rec = do(t, s, http.MethodGet, "/api/downloads", token, nil)
		if strings.Contains(rec.Body.String(), `"status":"completed"`) && strings.Contains(rec.Body.String(), "note.txt") {
			done = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !done {
		t.Fatalf("not completed %s", rec.Body.String())
	}
	rec = do(t, s, http.MethodPost, "/api/downloads", "", map[string]string{"url": upstream.URL})
	assertCode(t, rec, 401)
}
