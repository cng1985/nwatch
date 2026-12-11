package download

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClassifyAndRedact(t *testing.T) {
	scheme, err := classify("https://example.com/a.zip")
	if err != nil || scheme != SchemeHTTPS {
		t.Fatalf("%s %v", scheme, err)
	}
	scheme, err = classify("magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=demo")
	if err != nil || scheme != SchemeMagnet {
		t.Fatalf("%s %v", scheme, err)
	}
	if _, err := classify("file:///etc/passwd"); err != errBadURL {
		t.Fatalf("file %v", err)
	}
	if _, err := classify("magnet:?xt=urn:ed2k:abc"); err != errBadURL {
		t.Fatalf("magnet %v", err)
	}
	got := redactSource("ftp://alice:secret@example.com/a.bin", SchemeFTP)
	if strings.Contains(got, "secret") || !strings.Contains(got, "alice@") {
		t.Fatal(got)
	}
	if safeFileName("../../etc/passwd") == "../../etc/passwd" {
		t.Fatal(safeFileName("../../etc/passwd"))
	}
}

func TestFetchHTTPAndResume(t *testing.T) {
	payload := []byte("hello-download-body")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="hello.txt"`)
		if strings.HasPrefix(r.Header.Get("Range"), "bytes=") {
			w.Header().Set("Content-Range", "bytes 5-19/20")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload[5:])
			return
		}
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	dir := t.TempDir()
	part := filepath.Join(dir, "1.part")
	var total int64
	name, done, err := fetchHTTP(context.Background(), srv.URL+"/files/hello.txt", part, 0, func(_, sum int64) {
		if sum > total {
			total = sum
		}
	})
	if err != nil || name != "hello.txt" || done != int64(len(payload)) || total != int64(len(payload)) {
		t.Fatalf("name=%s done=%d total=%d err=%v", name, done, total, err)
	}
	body, err := os.ReadFile(part)
	if err != nil || string(body) != string(payload) {
		t.Fatalf("%q %v", body, err)
	}
	if err := os.WriteFile(part, payload[:5], 0o644); err != nil {
		t.Fatal(err)
	}
	name, done, err = fetchHTTP(context.Background(), srv.URL+"/resume", part, 0, nil)
	if err != nil || done != int64(len(payload)) {
		t.Fatalf("resume done=%d err=%v", done, err)
	}
	body, err = os.ReadFile(part)
	if err != nil || string(body) != string(payload) {
		t.Fatalf("resumed %q %v", body, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	blocked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
		_, _ = w.Write(payload)
	}))
	defer blocked.Close()
	if _, _, err := fetchHTTP(ctx, blocked.URL, filepath.Join(dir, "2.part"), 0, nil); err == nil {
		t.Fatal("canceled download should fail")
	}
}
