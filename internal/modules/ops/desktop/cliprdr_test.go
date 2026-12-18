package desktop

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// fakePeer 扮演 Windows 那一端的剪贴板。两边之间的消息照样切成小段再拼回去。
type fakePeer struct {
	t      *testing.T
	engine *clipEngine
	mu     sync.Mutex
	asm    chanAssembler
	in     chan []byte
}

const peerCaps = cbUseLongFormatNames | cbStreamFileClip | cbFileClipNoPaths | cbCanLockClipData | cbHugeFileSupport

func newPeer(t *testing.T, text, files bool) (*clipEngine, *fakePeer) {
	t.Helper()
	p := &fakePeer{t: t, in: make(chan []byte, 512)}
	p.engine = newClipEngine(func(msg []byte) error {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, frame := range chanFrames(msg) {
			whole, done, err := p.asm.add(frame)
			if err != nil {
				return err
			}
			if done {
				p.in <- whole
			}
		}
		return nil
	}, text, files)
	t.Cleanup(p.engine.Close)
	return p.engine, p
}

func (p *fakePeer) send(kind, flags uint16, body []byte) {
	var asm chanAssembler
	for _, frame := range chanFrames(clipPDU(kind, flags, body)) {
		whole, done, err := asm.add(frame)
		if err != nil {
			p.t.Fatal(err)
		}
		if done {
			p.engine.Push(whole)
		}
	}
}

func (p *fakePeer) expect(kind uint16) (uint16, []byte) {
	p.t.Helper()
	select {
	case msg := <-p.in:
		got := binary.LittleEndian.Uint16(msg)
		if got != kind {
			p.t.Fatalf("expected message %#x, got %#x", kind, got)
		}
		size := int(binary.LittleEndian.Uint32(msg[4:]))
		if size != len(msg)-8 {
			p.t.Fatalf("message %#x says %d bytes, carries %d", kind, size, len(msg)-8)
		}
		return binary.LittleEndian.Uint16(msg[2:]), msg[8:]
	case <-time.After(3 * time.Second):
		p.t.Fatalf("timed out waiting for message %#x", kind)
		return 0, nil
	}
}

// hello 走完开头的握手：对方报能力和就绪，这边回能力和一份格式清单。
func (p *fakePeer) hello(flags uint32) []byte {
	p.t.Helper()
	caps := make([]byte, 16)
	binary.LittleEndian.PutUint16(caps[0:], 1)
	binary.LittleEndian.PutUint16(caps[4:], 1)
	binary.LittleEndian.PutUint16(caps[6:], 12)
	binary.LittleEndian.PutUint32(caps[8:], 2)
	binary.LittleEndian.PutUint32(caps[12:], flags)
	p.send(cbClipCaps, 0, caps)
	p.send(cbMonitorReady, 0, nil)
	_, own := p.expect(cbClipCaps)
	_, list := p.expect(cbFormatList)
	p.send(cbFormatListResponse, cbResponseOK, nil)
	if !waitFor(func() bool { return p.engine.Ready() }) {
		p.t.Fatal("clipboard never became ready")
	}
	return append(own, list...)
}

func waitFor(ok func() bool) bool {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return ok()
}

type eventLog struct {
	mu   sync.Mutex
	list []ClipEvent
}

func (e *eventLog) add(ev ClipEvent) {
	e.mu.Lock()
	e.list = append(e.list, ev)
	e.mu.Unlock()
}

func (e *eventLog) last(kind string) (ClipEvent, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := len(e.list) - 1; i >= 0; i-- {
		if e.list[i].Kind == kind {
			return e.list[i], true
		}
	}
	return ClipEvent{}, false
}

func TestChanFramesRoundTrip(t *testing.T) {
	for _, size := range []int{0, 1, chanChunk - 1, chanChunk, chanChunk + 1, 5*chanChunk + 7} {
		msg := make([]byte, size)
		for i := range msg {
			msg[i] = byte(i * 7)
		}
		frames := chanFrames(msg)
		var asm chanAssembler
		var got []byte
		done := false
		for i, frame := range frames {
			if len(frame) > 8+chanChunk {
				t.Fatalf("frame %d carries %d bytes", i, len(frame)-8)
			}
			if total := int(binary.LittleEndian.Uint32(frame)); total != size {
				t.Fatalf("frame %d says total %d, want %d", i, total, size)
			}
			var err error
			got, done, err = asm.add(frame)
			if err != nil {
				t.Fatal(err)
			}
			if done != (i == len(frames)-1) {
				t.Fatalf("size %d: frame %d done=%v", size, i, done)
			}
		}
		if !done || !bytes.Equal(got, msg) {
			t.Fatalf("size %d did not survive the round trip", size)
		}
	}
	var asm chanAssembler
	if _, _, err := asm.add([]byte{4, 0, 0, 0, 0, 0, 0, 0, 1, 2}); err == nil {
		t.Fatal("a middle frame without a first frame was accepted")
	}
}

func TestClipHandshakeAnnouncesCapabilities(t *testing.T) {
	_, peer := newPeer(t, true, true)
	reply := peer.hello(peerCaps)
	flags := binary.LittleEndian.Uint32(reply[12:])
	if flags != peerCaps {
		t.Fatalf("announced capabilities %#x, want %#x", flags, peerCaps)
	}
	if len(reply) != 16 {
		t.Fatalf("first format list should be empty, got %d bytes", len(reply)-16)
	}

	_, textOnly := newPeer(t, true, false)
	reply = textOnly.hello(peerCaps)
	if flags := binary.LittleEndian.Uint32(reply[12:]); flags != cbUseLongFormatNames {
		t.Fatalf("with file transfer off the capabilities were %#x", flags)
	}
}

func TestClipTextGoesToRemote(t *testing.T) {
	engine, peer := newPeer(t, true, true)
	peer.hello(peerCaps)
	done := make(chan error, 1)
	go func() { done <- engine.SetText("第一行\n第二行") }()
	_, list := peer.expect(cbFormatList)
	formats := parseFormatList(list, true, false)
	if len(formats) != 1 || formats[0].id != cfUnicodeText {
		t.Fatalf("format list %+v", formats)
	}
	peer.send(cbFormatListResponse, cbResponseOK, nil)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	peer.send(cbFormatDataRequest, 0, u32(cfUnicodeText))
	flags, body := peer.expect(cbFormatDataResponse)
	if flags&cbResponseOK == 0 {
		t.Fatal("text request was refused")
	}
	if got := utf16Text(body); got != "第一行\r\n第二行" {
		t.Fatalf("remote got %q", got)
	}
	if len(body) < 2 || body[len(body)-1] != 0 || body[len(body)-2] != 0 {
		t.Fatal("text is not terminated")
	}
	// 没有放上去的格式要明确拒绝，否则 Windows 会一直等。
	peer.send(cbFormatDataRequest, 0, u32(2))
	if flags, _ := peer.expect(cbFormatDataResponse); flags&cbResponseFail == 0 {
		t.Fatal("unknown format was not refused")
	}
	if err := engine.SetText(string(make([]byte, clipMaxText+1))); err != ErrClipText {
		t.Fatalf("oversized text: %v", err)
	}
}

func TestClipTextComesFromRemote(t *testing.T) {
	engine, peer := newPeer(t, true, true)
	var log eventLog
	engine.OnEvent(log.add)
	peer.hello(peerCaps)
	list := append(u32(cfUnicodeText), 0, 0)
	list = append(list, u32(1)...)
	list = append(list, 0, 0)
	peer.send(cbFormatList, 0, list)
	if flags, _ := peer.expect(cbFormatListResponse); flags&cbResponseOK == 0 {
		t.Fatal("format list was not accepted")
	}
	_, ask := peer.expect(cbFormatDataRequest)
	if binary.LittleEndian.Uint32(ask) != cfUnicodeText {
		t.Fatalf("asked for format %d", binary.LittleEndian.Uint32(ask))
	}
	peer.send(cbFormatDataResponse, cbResponseOK, utf16Bytes("hello\r\n世界", true))
	if !waitFor(func() bool { _, ok := log.last("text"); return ok }) {
		t.Fatal("no text event")
	}
	if ev, _ := log.last("text"); ev.Text != "hello\n世界" {
		t.Fatalf("text %q", ev.Text)
	}
	// 页面把同一段文字再发回来时不用再告诉远程一次，否则会顶掉远程剪贴板里的其他格式。
	if err := engine.SetText("hello\n世界"); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-peer.in:
		t.Fatalf("echoed text was announced again: %x", msg[:8])
	case <-time.After(100 * time.Millisecond):
	}
}

func TestClipTextOffIgnoresRemoteText(t *testing.T) {
	engine, peer := newPeer(t, false, true)
	var log eventLog
	engine.OnEvent(log.add)
	peer.hello(peerCaps)
	peer.send(cbFormatList, 0, append(u32(cfUnicodeText), 0, 0))
	peer.expect(cbFormatListResponse)
	select {
	case msg := <-peer.in:
		t.Fatalf("text was requested while the clipboard is off: %x", msg[:8])
	case <-time.After(100 * time.Millisecond):
	}
	if err := engine.SetText("x"); err != ErrClipOff {
		t.Fatalf("SetText: %v", err)
	}
}

func writeTree(t *testing.T, root string, big []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "资料", "空目录"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "资料", "大文件.bin"), big, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestClipFilesGoToRemote(t *testing.T) {
	engine, peer := newPeer(t, true, true)
	peer.hello(peerCaps)
	root := t.TempDir()
	big := make([]byte, 3*chanChunk+123)
	for i := range big {
		big[i] = byte(i % 251)
	}
	writeTree(t, root, big)
	files, total, err := scanBatch(root)
	if err != nil {
		t.Fatal(err)
	}
	if total != int64(len(big)+5) || len(files) != 4 {
		t.Fatalf("scanned %d entries, %d bytes", len(files), total)
	}
	released := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- engine.SetFiles(files, func() { close(released) }) }()
	_, list := peer.expect(cbFormatList)
	formats := parseFormatList(list, true, false)
	if len(formats) != 1 || formats[0].name != clipFileListName {
		t.Fatalf("format list %+v", formats)
	}
	peer.send(cbFormatListResponse, cbResponseOK, nil)
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	peer.send(cbFormatDataRequest, 0, u32(formats[0].id))
	flags, body := peer.expect(cbFormatDataResponse)
	if flags&cbResponseOK == 0 {
		t.Fatal("file list was refused")
	}
	if len(body) != 4+4*fileDescriptorSize {
		t.Fatalf("file list is %d bytes", len(body))
	}
	got := decodeFileList(body)
	want := []struct {
		name string
		dir  bool
		size int64
	}{
		{"a.txt", false, 5},
		{"资料", true, 0},
		{`资料\大文件.bin`, false, int64(len(big))},
		{`资料\空目录`, true, 0},
	}
	for i, w := range want {
		if got[i].Name != w.name || got[i].Dir != w.dir || got[i].Size != w.size {
			t.Fatalf("entry %d = %+v, want %+v", i, got[i], w)
		}
	}
	if got[0].ModTime.IsZero() {
		t.Fatal("modified time was lost")
	}

	peer.send(cbLockClipData, 0, u32(77))
	ask := func(index, flags uint32, offset uint64, n uint32, lock bool) (uint16, []byte) {
		req := make([]byte, 24)
		binary.LittleEndian.PutUint32(req[0:], 9)
		binary.LittleEndian.PutUint32(req[4:], index)
		binary.LittleEndian.PutUint32(req[8:], flags)
		binary.LittleEndian.PutUint32(req[12:], uint32(offset))
		binary.LittleEndian.PutUint32(req[16:], uint32(offset>>32))
		binary.LittleEndian.PutUint32(req[20:], n)
		if lock {
			req = append(req, u32(77)...)
		}
		peer.send(cbFileContentsRequest, 0, req)
		f, b := peer.expect(cbFileContentsResponse)
		if binary.LittleEndian.Uint32(b) != 9 {
			t.Fatalf("answer is for stream %d", binary.LittleEndian.Uint32(b))
		}
		return f, b[4:]
	}
	if f, b := ask(2, fileContentsSize, 0, 8, true); f&cbResponseOK == 0 || binary.LittleEndian.Uint64(b) != uint64(len(big)) {
		t.Fatalf("size answer %x", b)
	}
	var back []byte
	for off := 0; off < len(big); {
		f, b := ask(2, fileContentsRange, uint64(off), 2000, true)
		if f&cbResponseOK == 0 || len(b) == 0 {
			t.Fatalf("range at %d failed", off)
		}
		back = append(back, b...)
		off += len(b)
	}
	if !bytes.Equal(back, big) {
		t.Fatal("file content changed on the way")
	}
	if f, b := ask(2, fileContentsRange, uint64(len(big)), 100, true); f&cbResponseOK == 0 || len(b) != 0 {
		t.Fatal("reading at the end should give an empty answer")
	}
	if f, _ := ask(1, fileContentsRange, 0, 100, true); f&cbResponseFail == 0 {
		t.Fatal("reading a folder was not refused")
	}
	if f, _ := ask(40, fileContentsRange, 0, 100, true); f&cbResponseFail == 0 {
		t.Fatal("reading a missing entry was not refused")
	}

	// 远程换了剪贴板内容，但粘贴还没结束：文件要留到解锁。
	peer.send(cbFormatList, 0, nil)
	peer.expect(cbFormatListResponse)
	select {
	case <-released:
		t.Fatal("files were dropped while the remote still holds a lock")
	case <-time.After(100 * time.Millisecond):
	}
	if f, b := ask(0, fileContentsRange, 0, 100, true); f&cbResponseOK == 0 || string(b) != "hello" {
		t.Fatalf("locked read gave %q", b)
	}
	peer.send(cbUnlockClipData, 0, u32(77))
	select {
	case <-released:
	case <-time.After(3 * time.Second):
		t.Fatal("files were not dropped after the unlock")
	}
	if f, _ := ask(0, fileContentsRange, 0, 100, false); f&cbResponseFail == 0 {
		t.Fatal("dropped files can still be read")
	}
}

func TestClipFilesNeedStreamSupport(t *testing.T) {
	engine, peer := newPeer(t, true, true)
	peer.hello(cbUseLongFormatNames)
	released := false
	err := engine.SetFiles([]ClipFile{{Name: "a.txt", Size: 1, Path: "/nonexistent"}}, func() { released = true })
	if err != ErrClipNoStream || !released {
		t.Fatalf("SetFiles = %v, released=%v", err, released)
	}
}

func TestClipFilesComeFromRemote(t *testing.T) {
	engine, peer := newPeer(t, true, true)
	var log eventLog
	engine.OnEvent(log.add)
	peer.hello(peerCaps)
	content := make([]byte, 5000)
	for i := range content {
		content[i] = byte(i * 3)
	}
	remote := []ClipFile{
		{Name: "报表", Dir: true},
		{Name: `报表\一月.xlsx`, Size: int64(len(content)), ModTime: time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC)},
	}
	const formatID = 0xC123
	entry := func(id uint32, name string) []byte {
		return append(u32(id), utf16Bytes(name, true)...)
	}
	list := append(entry(formatID, clipFileListName), entry(0xC124, "FileContents")...)
	peer.send(cbFormatList, 0, list)
	peer.expect(cbFormatListResponse)
	_, ask := peer.expect(cbFormatDataRequest)
	if binary.LittleEndian.Uint32(ask) != formatID {
		t.Fatalf("asked for format %#x", binary.LittleEndian.Uint32(ask))
	}
	peer.send(cbFormatDataResponse, cbResponseOK, encodeFileList(remote))
	if !waitFor(func() bool { _, ok := log.last("files"); return ok }) {
		t.Fatal("no files event")
	}
	ev, _ := log.last("files")
	if len(ev.Files) != 2 || !ev.Files[0].Dir || ev.Files[1].Name != `报表\一月.xlsx` || ev.Files[1].Size != int64(len(content)) {
		t.Fatalf("files %+v", ev.Files)
	}
	if !ev.Files[1].ModTime.Equal(remote[1].ModTime) {
		t.Fatalf("modified time %s", ev.Files[1].ModTime)
	}

	handle, err := engine.OpenRemote()
	if err != nil {
		t.Fatal(err)
	}
	_, lock := peer.expect(cbLockClipData)
	lockID := binary.LittleEndian.Uint32(lock)
	go func() {
		for {
			select {
			case msg := <-peer.in:
				if binary.LittleEndian.Uint16(msg) != cbFileContentsRequest {
					peer.in <- msg
					return
				}
				req := msg[8:]
				stream := binary.LittleEndian.Uint32(req[0:])
				index := binary.LittleEndian.Uint32(req[4:])
				offset := int(binary.LittleEndian.Uint32(req[12:]))
				n := int(binary.LittleEndian.Uint32(req[20:]))
				if len(req) < 28 || binary.LittleEndian.Uint32(req[24:]) != lockID || index != 1 {
					peer.send(cbFileContentsResponse, cbResponseFail, u32(stream))
					continue
				}
				end := offset + n
				if end > len(content) {
					end = len(content)
				}
				peer.send(cbFileContentsResponse, cbResponseOK, append(u32(stream), content[offset:end]...))
			case <-time.After(2 * time.Second):
				return
			}
		}
	}()
	var back []byte
	for off := int64(0); off < int64(len(content)); {
		data, err := handle.Read(context.Background(), 1, off, 1800)
		if err != nil {
			t.Fatal(err)
		}
		back = append(back, data...)
		off += int64(len(data))
	}
	if !bytes.Equal(back, content) {
		t.Fatal("downloaded content differs")
	}
	if _, err := handle.Read(context.Background(), 0, 0, 10); err == nil {
		t.Fatal("reading a folder should fail")
	}
	handle.Close()
	_, unlock := peer.expect(cbUnlockClipData)
	if binary.LittleEndian.Uint32(unlock) != lockID {
		t.Fatal("unlocked a different id")
	}

	// 远程剪贴板换成别的内容后，页面上的文件清单要清掉。
	peer.send(cbFormatList, 0, entry(0xC200, "HTML Format"))
	peer.expect(cbFormatListResponse)
	if !waitFor(func() bool { _, ok := log.last("empty"); return ok }) {
		t.Fatal("no empty event after the clipboard changed")
	}
	if _, err := engine.OpenRemote(); err != ErrClipNoFiles {
		t.Fatalf("OpenRemote after change: %v", err)
	}
}

func TestClipShortNamesStillCarryText(t *testing.T) {
	engine, peer := newPeer(t, true, true)
	var log eventLog
	engine.OnEvent(log.add)
	peer.hello(0)
	done := make(chan error, 1)
	go func() { done <- engine.SetText("abc") }()
	_, list := peer.expect(cbFormatList)
	if len(list) != 36 || binary.LittleEndian.Uint32(list) != cfUnicodeText {
		t.Fatalf("short format list is %d bytes", len(list))
	}
	peer.send(cbFormatListResponse, cbResponseOK, nil)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	short := make([]byte, 36)
	binary.LittleEndian.PutUint32(short, cfUnicodeText)
	peer.send(cbFormatList, 0, short)
	peer.expect(cbFormatListResponse)
	peer.expect(cbFormatDataRequest)
	peer.send(cbFormatDataResponse, cbResponseOK, utf16Bytes("xyz", true))
	if !waitFor(func() bool { ev, ok := log.last("text"); return ok && ev.Text == "xyz" }) {
		t.Fatal("no text event with short format names")
	}
}

func TestFileTimeRoundTrip(t *testing.T) {
	when := time.Date(2026, 12, 18, 12, 30, 45, 0, time.UTC)
	if got := fromFileTime(toFileTime(when)); !got.Equal(when) {
		t.Fatalf("got %s", got)
	}
	if toFileTime(time.Unix(0, 0)) != fileTimeEpoch {
		t.Fatal("1970 is not the known file time")
	}
	if !fromFileTime(0).IsZero() {
		t.Fatal("zero file time should stay empty")
	}
}

func TestCleanWinPath(t *testing.T) {
	cases := map[string]string{
		"a.txt":                  "a.txt",
		"文件夹/子 目录/b.txt":         "文件夹/子 目录/b.txt",
		`dir\c.txt`:              "dir/c.txt",
		"./x/./y":                "x/y",
		"a:b?.txt":               "a_b_.txt",
		"con.txt":                "_con.txt",
		"dir/NUL":                "dir/_NUL",
		"trailing. /name.":       "trailing/name",
		"tab\there":              "tab_here",
		"/abs/path":              "abs/path",
		"com1.tar.gz":            "_com1.tar.gz",
		"console.log":            "console.log",
		`quote"lt<gt>pipe|star*`: "quote_lt_gt_pipe_star_",
	}
	for in, want := range cases {
		got, err := cleanWinPath(in)
		if err != nil || got != want {
			t.Errorf("cleanWinPath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "..", "a/../b", "...", " ", "a/ /b"} {
		if got, err := cleanWinPath(bad); err == nil {
			t.Errorf("cleanWinPath(%q) = %q, want an error", bad, got)
		}
	}
	long := ""
	for len(long) < 300 {
		long += "abcdefghij/"
	}
	if _, err := cleanWinPath(long + "x"); err != ErrClipName {
		t.Errorf("long path: %v", err)
	}
}
