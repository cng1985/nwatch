package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestXrdpClipboard 拿本机的 xrdp 当对端，核对剪贴板协议。xrdp 的剪贴板是另一套独立实现，
// 两边能互通，说明消息格式没有写成只有自己看得懂。平时跳过，做法见 docs/acceptance.md。
//
//	NWATCH_XRDP=127.0.0.1:3390 NWATCH_XRDP_USER=用户 NWATCH_XRDP_PASS=密码 go test -run TestXrdpClipboard ./internal/modules/ops/desktop/
//
// 需要 xrdp（security_layer=rdp）、能用的 FUSE 和 xclip。NWATCH_XRDP_DISPLAY 是会话的 X 显示号，默认 :10。
// xrdp 不收文件夹，也不支持锁定剪贴板，这两点这里核对不到。
func TestXrdpClipboard(t *testing.T) {
	addr := os.Getenv("NWATCH_XRDP")
	if addr == "" {
		t.Skip("NWATCH_XRDP not set")
	}
	display := os.Getenv("NWATCH_XRDP_DISPLAY")
	if display == "" {
		display = ":10"
	}
	dialed, err := rdpDialer{}.Dial(context.Background(), Target{
		Address:   addr,
		Username:  os.Getenv("NWATCH_XRDP_USER"),
		Password:  os.Getenv("NWATCH_XRDP_PASS"),
		Width:     1024,
		Height:    768,
		ClipText:  true,
		ClipFiles: true,
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	screen := dialed.(*rdpScreen)
	defer screen.Close()
	screen.OnUpdate(func(Bitmap) {})
	var mu sync.Mutex
	var events []ClipEvent
	screen.clip.OnEvent(func(ev ClipEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	})
	wait := func(kind string) ClipEvent {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			for i := len(events) - 1; i >= 0; i-- {
				if events[i].Kind == kind {
					ev := events[i]
					events = nil
					mu.Unlock()
					return ev
				}
			}
			mu.Unlock()
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for a %s event", kind)
		return ClipEvent{}
	}
	deadline := time.Now().Add(20 * time.Second)
	for !screen.clip.Ready() {
		if time.Now().After(deadline) {
			t.Fatal("clipboard never became ready")
		}
		time.Sleep(50 * time.Millisecond)
	}
	// xclip 写入后留在后台当剪贴板的主人，所以写的时候不等它的输出。
	xclip := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command("xclip", append([]string{"-selection", "clipboard"}, args...)...)
		cmd.Env = append(os.Environ(), "DISPLAY="+display)
		if stdin != "" {
			cmd.Stdin = strings.NewReader(stdin)
			if err := cmd.Run(); err != nil {
				t.Fatalf("xclip %v: %v", args, err)
			}
			return ""
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("xclip %v: %v %s", args, err, out)
		}
		return string(out)
	}

	xclip("来自 xrdp 的文字\nsecond line", "-i")
	if ev := wait("text"); ev.Text != "来自 xrdp 的文字\nsecond line" {
		t.Fatalf("text from xrdp arrived as %q", ev.Text)
	}
	if err := screen.clip.SetText("来自 nwatch\n第二行"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if got := strings.ReplaceAll(xclip("", "-o"), "\r\n", "\n"); got != "来自 nwatch\n第二行" {
		t.Fatalf("xrdp clipboard holds %q", got)
	}

	big := make([]byte, 5<<20+4321)
	for i := range big {
		big[i] = byte((i * 31) ^ (i >> 8))
	}
	want := sha256.Sum256(big)

	// 上传：文件放到远程剪贴板，xrdp 那边按路径读出来。
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("hello xrdp"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "大 文件.bin"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	files, _, err := scanBatch(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := screen.clip.SetFiles(files, func() {}); err != nil {
		t.Fatalf("set files: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	seen := 0
	for _, line := range strings.Split(strings.ReplaceAll(xclip("", "-o", "-t", "text/uri-list"), "\r", ""), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parsed, err := url.Parse(strings.TrimSpace(line))
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(parsed.Path)
		if err != nil {
			t.Fatalf("xrdp could not read %s: %v", parsed.Path, err)
		}
		switch filepath.Base(parsed.Path) {
		case "a.txt":
			if string(data) != "hello xrdp" {
				t.Fatalf("a.txt arrived as %q", data)
			}
		case "大 文件.bin":
			if sha256.Sum256(data) != want {
				t.Fatal("the large file changed on the way to xrdp")
			}
		default:
			t.Fatalf("xrdp offers an unexpected file %s", parsed.Path)
		}
		seen++
	}
	if seen != 2 {
		t.Fatalf("xrdp offers %d files, want 2", seen)
	}

	// 下载：xrdp 那边复制文件，这边按段取回。
	remoteDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(remoteDir, "远程 文件.bin"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remoteDir, "b.txt"), []byte("from xrdp"), 0o644); err != nil {
		t.Fatal(err)
	}
	xclip("file://"+filepath.Join(remoteDir, "远程 文件.bin")+"\r\nfile://"+filepath.Join(remoteDir, "b.txt")+"\r\n", "-i", "-t", "text/uri-list")
	if ev := wait("files"); len(ev.Files) != 2 {
		t.Fatalf("xrdp announced %d files", len(ev.Files))
	}
	remote, err := screen.clip.OpenRemote()
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	checked := false
	for i, f := range remote.Files() {
		if f.Name != "远程 文件.bin" {
			continue
		}
		if f.Size != int64(len(big)) {
			t.Fatalf("size %d, want %d", f.Size, len(big))
		}
		h := sha256.New()
		for off := int64(0); off < f.Size; {
			data, err := remote.Read(context.Background(), i, off, remoteChunk)
			if err != nil {
				t.Fatalf("read at %d: %v", off, err)
			}
			if len(data) == 0 {
				t.Fatalf("empty read at %d", off)
			}
			h.Write(data)
			off += int64(len(data))
		}
		if !bytes.Equal(h.Sum(nil), want[:]) {
			t.Fatal("the large file changed on the way back from xrdp")
		}
		checked = true
	}
	if !checked {
		t.Fatal("the large file is missing from what xrdp announced")
	}
}
