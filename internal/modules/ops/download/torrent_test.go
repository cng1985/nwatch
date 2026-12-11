package download

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestTorrentFileStartsWithMetadata(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "示例")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "hello.txt"), []byte("hello torrent"), 0o644); err != nil {
		t.Fatal(err)
	}
	var info metainfo.Info
	info.PieceLength = 16 * 1024
	if err := info.BuildFromFilePath(src); err != nil {
		t.Fatal(err)
	}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	mi := metainfo.MetaInfo{Announce: "http://127.0.0.1:9/announce", InfoBytes: infoBytes}
	var buf bytes.Buffer
	if err := mi.Write(&buf); err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(sqlite.Open(filepath.Join(root, "t.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&Task{}); err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(Options{
		Enabled:       true,
		Dir:           filepath.Join(root, "downloads"),
		MaxConcurrent: 1,
		MaxBytes:      32 << 20,
		Torrent:       true,
	}, NewRepository(db), nil)
	engine.Start()
	defer engine.Stop()
	task, err := engine.AddTorrent("", "tester", buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		for _, item := range engine.List() {
			if item.ID == task.ID && (item.Size > 0 || item.Name == "示例" || item.Status == StatusFailed) {
				if item.Status == StatusFailed {
					t.Fatalf("failed early: %s", item.Error)
				}
				if item.Size != int64(len("hello torrent")) && item.Name != "示例" {
					t.Fatalf("%+v", item)
				}
				return
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("metadata not ready: %+v", engine.List())
}
