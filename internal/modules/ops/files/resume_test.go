package files

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestResumeContinuesAfterPartial(t *testing.T) {
	root := t.TempDir()
	svc := New(Options{Enabled: true, Roots: []string{root}, MaxUpload: 1 << 20})
	const body = "abcdefghijklmnopqrstuvwxyz"
	first, err := svc.OpenResume(root, "docs/说明.txt", int64(len(body)))
	if err != nil || first.Offset != 0 || first.Done || first.Chunk != UploadChunk {
		t.Fatalf("%+v %v", first, err)
	}
	part, err := svc.WriteResume(root, "docs/说明.txt", 0, bytes.NewReader([]byte(body[:10])))
	if err != nil || part.Offset != 10 || part.Done {
		t.Fatalf("%+v %v", part, err)
	}
	again, err := svc.OpenResume(root, "docs/说明.txt", int64(len(body)))
	if err != nil || again.Offset != 10 || again.Done {
		t.Fatalf("resume %+v %v", again, err)
	}
	if _, err := svc.WriteResume(root, "docs/说明.txt", 0, bytes.NewReader([]byte("xxxx"))); err != ErrOffset {
		t.Fatalf("mismatch %v", err)
	}
	done, err := svc.WriteResume(root, "docs/说明.txt", 10, bytes.NewReader([]byte(body[10:])))
	if err != nil || !done.Done || done.Offset != int64(len(body)) {
		t.Fatalf("done %+v %v", done, err)
	}
	got, err := os.ReadFile(filepath.Join(root, "docs", "说明.txt"))
	if err != nil || string(got) != body {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "说明.txt.nwatch-part")); !os.IsNotExist(err) {
		t.Fatalf("partial left behind: %v", err)
	}
	list, err := svc.List(filepath.Join(root, "docs"), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range list.Items {
		if IsPartName(item.Name) {
			t.Fatalf("listed partial %s", item.Name)
		}
	}
	if _, err := svc.OpenResume(root, "../escape.txt", 4); err != ErrBadPath {
		t.Fatalf("escape %v", err)
	}
}

func TestUploadAllowsTwoGiB(t *testing.T) {
	root := t.TempDir()
	svc := New(Options{Enabled: true, Roots: []string{root}, MaxUpload: 2 << 30})
	if _, err := svc.OpenResume(root, "a.bin", (2<<30)+1); err != ErrTooLarge {
		t.Fatalf("over limit %v", err)
	}
	opened, err := svc.OpenResume(root, "a.bin", 1)
	if err != nil || opened.Size != 1 {
		t.Fatalf("%+v %v", opened, err)
	}
}
