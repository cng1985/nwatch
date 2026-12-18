package desktop

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

// 剪贴板通道（cliprdr）。文字按 Unicode 文本交换，文件按文件流交换：
// 一边先给出文件清单，另一边粘贴时再按段来取内容。

const clipChannelName = "cliprdr"

const (
	cbMonitorReady         = 0x0001
	cbFormatList           = 0x0002
	cbFormatListResponse   = 0x0003
	cbFormatDataRequest    = 0x0004
	cbFormatDataResponse   = 0x0005
	cbClipCaps             = 0x0007
	cbFileContentsRequest  = 0x0008
	cbFileContentsResponse = 0x0009
	cbLockClipData         = 0x000A
	cbUnlockClipData       = 0x000B

	cbResponseOK   = 0x0001
	cbResponseFail = 0x0002
	cbASCIINames   = 0x0004

	cbUseLongFormatNames = 0x00000002
	cbStreamFileClip     = 0x00000004
	cbFileClipNoPaths    = 0x00000008
	cbCanLockClipData    = 0x00000010
	cbHugeFileSupport    = 0x00000020

	cfUnicodeText      = 13
	clipFileListFormat = 0xC0FE
	clipFileListName   = "FileGroupDescriptorW"

	fileContentsSize  = 0x00000001
	fileContentsRange = 0x00000002

	fdAttributes = 0x00000004
	fdWritesTime = 0x00000020
	fdFileSize   = 0x00000040
	fdProgressUI = 0x00004000

	fileAttrDirectory = 0x00000010
	fileAttrNormal    = 0x00000080

	fileDescriptorSize = 592
	clipNameMax        = 259

	clipMaxText   = 1 << 20
	clipMaxFiles  = 20000
	clipMaxServe  = 4 << 20
	clipAckWait   = 2 * time.Second
	clipReadWait  = 60 * time.Second
	clipInboxSize = 64
)

var (
	ErrClipOff      = errors.New("这台主机的剪贴板没有打开")
	ErrClipNotReady = errors.New("远程电脑的剪贴板还没有准备好，登录到桌面后再试")
	ErrClipNoFiles  = errors.New("远程电脑没有复制文件")
	ErrClipChanged  = errors.New("远程电脑的剪贴板已经换了内容")
	ErrClipRefused  = errors.New("远程电脑没有接受这次内容")
	ErrClipTimeout  = errors.New("远程电脑没有回应")
	ErrClipText     = errors.New("文字超过 1MB，不能放到剪贴板")
	ErrClipName     = errors.New("文件路径太长，Windows 最多 259 个字符")
	ErrClipNoStream = errors.New("远程电脑不支持在剪贴板里传文件")
)

// ClipFile 是剪贴板里的一个文件或文件夹。Name 是相对路径，层级之间用反斜杠。
type ClipFile struct {
	Name    string
	Size    int64
	Dir     bool
	ModTime time.Time
	// Path 是本机磁盘上的位置，只有从本机放上去的文件才有。
	Path string
}

// ClipEvent 是远程剪贴板的一次变化。Kind 是 text、files 或 empty。
type ClipEvent struct {
	Kind  string
	Seq   uint32
	Text  string
	Files []ClipFile
}

// Clipboard 是一条远程桌面上的剪贴板。
type Clipboard interface {
	Ready() bool
	OnEvent(func(ClipEvent))
	SetText(text string) error
	// SetFiles 把文件放到远程剪贴板。这批文件不再需要时调用 release。
	SetFiles(files []ClipFile, release func()) error
	OpenRemote() (RemoteFiles, error)
}

// RemoteFiles 是远程电脑复制的一批文件。读完后要 Close。
type RemoteFiles interface {
	Files() []ClipFile
	Read(ctx context.Context, index int, offset int64, n int) ([]byte, error)
	Close()
}

type clipBatch struct {
	files    []ClipFile
	release  func()
	current  bool
	locks    int
	released bool
}

type clipAsk struct {
	format uint32
	files  bool
	seq    uint32
}

type clipReply struct {
	data []byte
	ok   bool
}

type clipEngine struct {
	send  func([]byte) error
	text  bool
	files bool

	mu      sync.Mutex
	on      func(ClipEvent)
	ready   bool
	closed  bool
	peer    uint32
	hasCaps bool

	localText string
	hasText   bool
	batch     *clipBatch
	locks     map[uint32]*clipBatch
	acks      []chan bool

	seq         uint32
	remoteText  string
	remoteFiles []ClipFile
	asks        []clipAsk
	streams     map[uint32]chan clipReply
	nextStream  uint32
	nextLock    uint32

	fmu      sync.Mutex
	openFile *os.File
	openPath string

	inbox chan []byte
	stop  chan struct{}
	once  sync.Once
}

func newClipEngine(send func([]byte) error, text, files bool) *clipEngine {
	c := &clipEngine{
		send:    send,
		text:    text,
		files:   files,
		locks:   map[uint32]*clipBatch{},
		streams: map[uint32]chan clipReply{},
		inbox:   make(chan []byte, clipInboxSize),
		stop:    make(chan struct{}),
	}
	go c.run()
	return c
}

func (c *clipEngine) run() {
	for {
		select {
		case <-c.stop:
			return
		case msg := <-c.inbox:
			c.handle(msg)
		}
	}
}

// Push 交给剪贴板一条已经拼好的消息。由读连接的协程调用，不在这里处理。
func (c *clipEngine) Push(msg []byte) {
	select {
	case <-c.stop:
	case c.inbox <- msg:
	}
}

func (c *clipEngine) Close() {
	c.once.Do(func() {
		close(c.stop)
		c.mu.Lock()
		c.closed = true
		c.ready = false
		var drop []*clipBatch
		if c.batch != nil {
			c.batch.current = false
			drop = append(drop, c.batch)
			c.batch = nil
		}
		for id, b := range c.locks {
			b.locks = 0
			drop = append(drop, b)
			delete(c.locks, id)
		}
		for id, ch := range c.streams {
			close(ch)
			delete(c.streams, id)
		}
		for _, ch := range c.acks {
			close(ch)
		}
		c.acks = nil
		release := c.releasable(drop...)
		c.mu.Unlock()
		c.runRelease(release)
	})
}

func (c *clipEngine) Ready() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ready && !c.closed
}

func (c *clipEngine) OnEvent(fn func(ClipEvent)) {
	c.mu.Lock()
	c.on = fn
	c.mu.Unlock()
}

func (c *clipEngine) emit(ev ClipEvent) {
	c.mu.Lock()
	fn := c.on
	c.mu.Unlock()
	if fn != nil {
		fn(ev)
	}
}

// releasable 挑出已经不在剪贴板上、对方也没有锁住的批次。调用时要持有 mu。
func (c *clipEngine) releasable(batches ...*clipBatch) []func() {
	var out []func()
	for _, b := range batches {
		if b == nil || b.released || b.current || b.locks > 0 {
			continue
		}
		b.released = true
		if b.release != nil {
			out = append(out, b.release)
		}
	}
	return out
}

func (c *clipEngine) runRelease(list []func()) {
	if len(list) == 0 {
		return
	}
	c.closeCached()
	for _, fn := range list {
		fn()
	}
}

func (c *clipEngine) longNames() bool {
	return c.hasCaps && c.peer&cbUseLongFormatNames != 0
}

func (c *clipEngine) streamOK() bool {
	return c.files && c.hasCaps && c.peer&cbStreamFileClip != 0 && c.longNames()
}

func (c *clipEngine) canLock() bool {
	return c.streamOK() && c.peer&cbCanLockClipData != 0
}

func clipPDU(kind, flags uint16, body []byte) []byte {
	out := make([]byte, 8+len(body))
	binary.LittleEndian.PutUint16(out[0:], kind)
	binary.LittleEndian.PutUint16(out[2:], flags)
	binary.LittleEndian.PutUint32(out[4:], uint32(len(body)))
	copy(out[8:], body)
	return out
}

func (c *clipEngine) write(kind, flags uint16, body []byte) error {
	return c.send(clipPDU(kind, flags, body))
}

func u32(v uint32) []byte {
	out := make([]byte, 4)
	binary.LittleEndian.PutUint32(out, v)
	return out
}

func (c *clipEngine) handle(msg []byte) {
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("处理远程剪贴板失败", "err", rec)
		}
	}()
	if len(msg) < 8 {
		return
	}
	kind := binary.LittleEndian.Uint16(msg[0:])
	flags := binary.LittleEndian.Uint16(msg[2:])
	size := int(binary.LittleEndian.Uint32(msg[4:]))
	body := msg[8:]
	if size >= 0 && size < len(body) {
		body = body[:size]
	}
	switch kind {
	case cbClipCaps:
		c.onCaps(body)
	case cbMonitorReady:
		c.onMonitorReady()
	case cbFormatList:
		c.onFormatList(flags, body)
	case cbFormatListResponse:
		c.onFormatListResponse(flags)
	case cbFormatDataRequest:
		c.onDataRequest(body)
	case cbFormatDataResponse:
		c.onDataResponse(flags, body)
	case cbFileContentsRequest:
		c.onContentsRequest(body)
	case cbFileContentsResponse:
		c.onContentsResponse(flags, body)
	case cbLockClipData:
		c.onLock(body)
	case cbUnlockClipData:
		c.onUnlock(body)
	}
}

func (c *clipEngine) onCaps(body []byte) {
	if len(body) < 4 {
		return
	}
	count := int(binary.LittleEndian.Uint16(body[0:]))
	rest := body[4:]
	var general uint32
	for i := 0; i < count && len(rest) >= 4; i++ {
		kind := binary.LittleEndian.Uint16(rest[0:])
		length := int(binary.LittleEndian.Uint16(rest[2:]))
		if length < 4 || length > len(rest) {
			break
		}
		if kind == 1 && length >= 12 {
			general = binary.LittleEndian.Uint32(rest[8:])
		}
		rest = rest[length:]
	}
	c.mu.Lock()
	c.peer = general
	c.hasCaps = true
	c.mu.Unlock()
}

func (c *clipEngine) ownCaps() []byte {
	flags := uint32(cbUseLongFormatNames)
	if c.files {
		flags |= cbStreamFileClip | cbFileClipNoPaths | cbCanLockClipData | cbHugeFileSupport
	}
	body := make([]byte, 16)
	binary.LittleEndian.PutUint16(body[0:], 1)
	binary.LittleEndian.PutUint16(body[4:], 1)
	binary.LittleEndian.PutUint16(body[6:], 12)
	binary.LittleEndian.PutUint32(body[8:], 2)
	binary.LittleEndian.PutUint32(body[12:], flags)
	return body
}

func (c *clipEngine) onMonitorReady() {
	if err := c.write(cbClipCaps, 0, c.ownCaps()); err != nil {
		return
	}
	c.mu.Lock()
	c.ready = true
	list := c.localFormats()
	c.acks = append(c.acks, make(chan bool, 1))
	c.mu.Unlock()
	_ = c.write(cbFormatList, 0, list)
}

// localFormats 给出本机现在放在剪贴板上的格式清单。调用时要持有 mu。
func (c *clipEngine) localFormats() []byte {
	switch {
	case c.batch != nil && c.batch.current && c.streamOK():
		return c.formatEntry(clipFileListFormat, clipFileListName)
	case c.hasText && c.text:
		return c.formatEntry(cfUnicodeText, "")
	default:
		return nil
	}
}

func (c *clipEngine) formatEntry(id uint32, name string) []byte {
	if !c.longNames() {
		out := make([]byte, 36)
		binary.LittleEndian.PutUint32(out, id)
		units := utf16.Encode([]rune(name))
		for i := 0; i < len(units) && i < 15; i++ {
			binary.LittleEndian.PutUint16(out[4+i*2:], units[i])
		}
		return out
	}
	units := utf16.Encode([]rune(name))
	out := make([]byte, 4+len(units)*2+2)
	binary.LittleEndian.PutUint32(out, id)
	for i, u := range units {
		binary.LittleEndian.PutUint16(out[4+i*2:], u)
	}
	return out
}

type clipFormat struct {
	id   uint32
	name string
}

func parseFormatList(body []byte, long, ascii bool) []clipFormat {
	var out []clipFormat
	if !long {
		for len(body) >= 36 {
			id := binary.LittleEndian.Uint32(body)
			raw := body[4:36]
			name := ""
			if ascii {
				if i := strings.IndexByte(string(raw), 0); i >= 0 {
					raw = raw[:i]
				}
				name = string(raw)
			} else {
				name = utf16Text(raw)
			}
			out = append(out, clipFormat{id: id, name: name})
			body = body[36:]
		}
		return out
	}
	for len(body) >= 6 {
		id := binary.LittleEndian.Uint32(body)
		body = body[4:]
		end := 0
		for end+1 < len(body) && (body[end] != 0 || body[end+1] != 0) {
			end += 2
		}
		name := utf16Text(body[:end])
		out = append(out, clipFormat{id: id, name: name})
		if end+2 > len(body) {
			break
		}
		body = body[end+2:]
	}
	return out
}

// utf16Text 读一段小端 UTF-16，遇到结束符就停。
func utf16Text(raw []byte) string {
	units := make([]uint16, 0, len(raw)/2)
	for i := 0; i+1 < len(raw); i += 2 {
		u := binary.LittleEndian.Uint16(raw[i:])
		if u == 0 {
			break
		}
		units = append(units, u)
	}
	return string(utf16.Decode(units))
}

func utf16Bytes(text string, terminate bool) []byte {
	units := utf16.Encode([]rune(text))
	n := len(units) * 2
	if terminate {
		n += 2
	}
	out := make([]byte, n)
	for i, u := range units {
		binary.LittleEndian.PutUint16(out[i*2:], u)
	}
	return out
}

func toCRLF(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.ReplaceAll(text, "\n", "\r\n")
}

func fromCRLF(text string) string {
	return strings.ReplaceAll(text, "\r\n", "\n")
}

func (c *clipEngine) onFormatList(flags uint16, body []byte) {
	c.mu.Lock()
	formats := parseFormatList(body, c.longNames(), flags&cbASCIINames != 0)
	c.seq++
	seq := c.seq
	c.remoteText = ""
	c.remoteFiles = nil
	c.hasText = false
	c.localText = ""
	var release []func()
	if c.batch != nil {
		old := c.batch
		old.current = false
		c.batch = nil
		release = c.releasable(old)
	}
	var ask *clipAsk
	hasText := false
	for _, f := range formats {
		if f.name == clipFileListName && c.streamOK() {
			ask = &clipAsk{format: f.id, files: true, seq: seq}
			break
		}
		if f.id == cfUnicodeText && f.name == "" {
			hasText = true
		}
	}
	if ask == nil && hasText && c.text {
		ask = &clipAsk{format: cfUnicodeText, seq: seq}
	}
	if ask != nil {
		c.asks = append(c.asks, *ask)
	}
	c.mu.Unlock()
	c.runRelease(release)
	_ = c.write(cbFormatListResponse, cbResponseOK, nil)
	if ask == nil {
		c.emit(ClipEvent{Kind: "empty", Seq: seq})
		return
	}
	if err := c.write(cbFormatDataRequest, 0, u32(ask.format)); err != nil {
		c.mu.Lock()
		if n := len(c.asks); n > 0 {
			c.asks = c.asks[:n-1]
		}
		c.mu.Unlock()
	}
}

func (c *clipEngine) onFormatListResponse(flags uint16) {
	c.mu.Lock()
	var ch chan bool
	if len(c.acks) > 0 {
		ch = c.acks[0]
		c.acks = c.acks[1:]
	}
	c.mu.Unlock()
	if ch != nil {
		ch <- flags&cbResponseOK != 0
	}
}

func (c *clipEngine) onDataRequest(body []byte) {
	if len(body) < 4 {
		_ = c.write(cbFormatDataResponse, cbResponseFail, nil)
		return
	}
	format := binary.LittleEndian.Uint32(body)
	c.mu.Lock()
	var out []byte
	ok := false
	switch {
	case format == cfUnicodeText && c.hasText && c.text:
		out = utf16Bytes(toCRLF(c.localText), true)
		ok = true
	case format == clipFileListFormat && c.batch != nil && c.batch.current:
		out = encodeFileList(c.batch.files)
		ok = true
	}
	c.mu.Unlock()
	if !ok {
		_ = c.write(cbFormatDataResponse, cbResponseFail, nil)
		return
	}
	_ = c.write(cbFormatDataResponse, cbResponseOK, out)
}

func (c *clipEngine) onDataResponse(flags uint16, body []byte) {
	c.mu.Lock()
	if len(c.asks) == 0 {
		c.mu.Unlock()
		return
	}
	ask := c.asks[0]
	c.asks = c.asks[1:]
	if ask.seq != c.seq || flags&cbResponseOK == 0 {
		c.mu.Unlock()
		return
	}
	var ev ClipEvent
	if ask.files {
		files := decodeFileList(body)
		if len(files) == 0 {
			c.mu.Unlock()
			return
		}
		c.remoteFiles = files
		ev = ClipEvent{Kind: "files", Seq: ask.seq, Files: append([]ClipFile(nil), files...)}
	} else {
		if len(body) > clipMaxText*2+2 {
			c.mu.Unlock()
			return
		}
		text := fromCRLF(utf16Text(body))
		c.remoteText = text
		ev = ClipEvent{Kind: "text", Seq: ask.seq, Text: text}
	}
	c.mu.Unlock()
	c.emit(ev)
}

func (c *clipEngine) onLock(body []byte) {
	if len(body) < 4 {
		return
	}
	id := binary.LittleEndian.Uint32(body)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.batch == nil || c.locks[id] != nil {
		return
	}
	c.batch.locks++
	c.locks[id] = c.batch
}

func (c *clipEngine) onUnlock(body []byte) {
	if len(body) < 4 {
		return
	}
	id := binary.LittleEndian.Uint32(body)
	c.mu.Lock()
	b := c.locks[id]
	delete(c.locks, id)
	var release []func()
	if b != nil {
		if b.locks > 0 {
			b.locks--
		}
		release = c.releasable(b)
	}
	c.mu.Unlock()
	c.runRelease(release)
}

func (c *clipEngine) onContentsRequest(body []byte) {
	if len(body) < 24 {
		return
	}
	stream := binary.LittleEndian.Uint32(body[0:])
	index := int(binary.LittleEndian.Uint32(body[4:]))
	flags := binary.LittleEndian.Uint32(body[8:])
	offset := int64(binary.LittleEndian.Uint32(body[12:])) | int64(binary.LittleEndian.Uint32(body[16:]))<<32
	want := int(binary.LittleEndian.Uint32(body[20:]))
	c.mu.Lock()
	batch := c.batch
	if len(body) >= 28 {
		if locked := c.locks[binary.LittleEndian.Uint32(body[24:])]; locked != nil {
			batch = locked
		}
	}
	var file ClipFile
	found := batch != nil && !batch.released && index >= 0 && index < len(batch.files)
	if found {
		file = batch.files[index]
	}
	c.mu.Unlock()
	fail := func() { _ = c.write(cbFileContentsResponse, cbResponseFail, u32(stream)) }
	if !found {
		fail()
		return
	}
	if flags&fileContentsSize != 0 {
		out := make([]byte, 12)
		binary.LittleEndian.PutUint32(out, stream)
		binary.LittleEndian.PutUint64(out[4:], uint64(file.Size))
		_ = c.write(cbFileContentsResponse, cbResponseOK, out)
		return
	}
	if flags&fileContentsRange == 0 || file.Dir || file.Path == "" || offset < 0 || want < 0 {
		fail()
		return
	}
	if want > clipMaxServe {
		want = clipMaxServe
	}
	out := make([]byte, 4+want)
	binary.LittleEndian.PutUint32(out, stream)
	n, err := c.readLocal(file.Path, offset, out[4:])
	if err != nil {
		slog.Warn("读取要上传到远程桌面的文件失败", "err", err.Error())
		fail()
		return
	}
	_ = c.write(cbFileContentsResponse, cbResponseOK, out[:4+n])
}

// readLocal 从本机文件里读一段。连续读同一个文件时不重复打开。
func (c *clipEngine) readLocal(path string, offset int64, buf []byte) (int, error) {
	c.fmu.Lock()
	defer c.fmu.Unlock()
	if c.openFile == nil || c.openPath != path {
		if c.openFile != nil {
			_ = c.openFile.Close()
			c.openFile = nil
		}
		file, err := os.Open(path)
		if err != nil {
			return 0, err
		}
		c.openFile = file
		c.openPath = path
	}
	n, err := c.openFile.ReadAt(buf, offset)
	if err != nil && err != io.EOF {
		return 0, err
	}
	return n, nil
}

func (c *clipEngine) closeCached() {
	c.fmu.Lock()
	if c.openFile != nil {
		_ = c.openFile.Close()
		c.openFile = nil
		c.openPath = ""
	}
	c.fmu.Unlock()
}

func (c *clipEngine) onContentsResponse(flags uint16, body []byte) {
	if len(body) < 4 {
		return
	}
	stream := binary.LittleEndian.Uint32(body)
	c.mu.Lock()
	ch := c.streams[stream]
	delete(c.streams, stream)
	c.mu.Unlock()
	if ch == nil {
		return
	}
	ch <- clipReply{data: body[4:], ok: flags&cbResponseOK != 0}
}

// announce 把本机的格式清单发给远程，并等它确认。调用前已经改好本机内容。
func (c *clipEngine) announce(list []byte) error {
	ack := make(chan bool, 1)
	c.mu.Lock()
	c.acks = append(c.acks, ack)
	c.mu.Unlock()
	if err := c.write(cbFormatList, 0, list); err != nil {
		c.mu.Lock()
		for i, ch := range c.acks {
			if ch == ack {
				c.acks = append(c.acks[:i], c.acks[i+1:]...)
				break
			}
		}
		c.mu.Unlock()
		return err
	}
	timer := time.NewTimer(clipAckWait)
	defer timer.Stop()
	select {
	case ok, open := <-ack:
		if open && !ok {
			return ErrClipRefused
		}
		return nil
	case <-timer.C:
		return nil
	case <-c.stop:
		return errClosed
	}
}

func (c *clipEngine) SetText(text string) error {
	if !c.text {
		return ErrClipOff
	}
	if len(text) > clipMaxText {
		return ErrClipText
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errClosed
	}
	if !c.hasText && (c.batch == nil || !c.batch.current) && c.remoteText == text && text != "" {
		c.mu.Unlock()
		return nil
	}
	if c.hasText && c.localText == text {
		c.mu.Unlock()
		return nil
	}
	c.localText = text
	c.hasText = true
	var release []func()
	if c.batch != nil {
		old := c.batch
		old.current = false
		c.batch = nil
		release = c.releasable(old)
	}
	ready := c.ready
	list := c.localFormats()
	c.mu.Unlock()
	c.runRelease(release)
	if !ready {
		return nil
	}
	return c.announce(list)
}

func (c *clipEngine) SetFiles(files []ClipFile, release func()) error {
	fail := func(err error) error {
		if release != nil {
			release()
		}
		return err
	}
	if !c.files {
		return fail(ErrClipOff)
	}
	if len(files) == 0 || len(files) > clipMaxFiles {
		return fail(ErrClipNoFiles)
	}
	for _, f := range files {
		if n := len(utf16.Encode([]rune(f.Name))); n == 0 || n > clipNameMax {
			return fail(ErrClipName)
		}
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return fail(errClosed)
	}
	if !c.ready {
		c.mu.Unlock()
		return fail(ErrClipNotReady)
	}
	if !c.streamOK() {
		c.mu.Unlock()
		return fail(ErrClipNoStream)
	}
	var drop []func()
	if c.batch != nil {
		old := c.batch
		old.current = false
		drop = c.releasable(old)
	}
	c.batch = &clipBatch{files: append([]ClipFile(nil), files...), release: release, current: true}
	c.hasText = false
	c.localText = ""
	list := c.localFormats()
	c.mu.Unlock()
	c.runRelease(drop)
	return c.announce(list)
}

type clipRemote struct {
	c      *clipEngine
	seq    uint32
	files  []ClipFile
	lockID uint32
	locked bool
	once   sync.Once
}

func (c *clipEngine) OpenRemote() (RemoteFiles, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errClosed
	}
	if !c.ready {
		c.mu.Unlock()
		return nil, ErrClipNotReady
	}
	if len(c.remoteFiles) == 0 {
		c.mu.Unlock()
		return nil, ErrClipNoFiles
	}
	r := &clipRemote{c: c, seq: c.seq, files: append([]ClipFile(nil), c.remoteFiles...)}
	if c.canLock() {
		c.nextLock++
		r.lockID = c.nextLock
		r.locked = true
	}
	c.mu.Unlock()
	if r.locked {
		if err := c.write(cbLockClipData, 0, u32(r.lockID)); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (r *clipRemote) Files() []ClipFile { return r.files }

func (r *clipRemote) Close() {
	r.once.Do(func() {
		if r.locked {
			_ = r.c.write(cbUnlockClipData, 0, u32(r.lockID))
		}
	})
}

func (r *clipRemote) Read(ctx context.Context, index int, offset int64, n int) ([]byte, error) {
	c := r.c
	if index < 0 || index >= len(r.files) || r.files[index].Dir || n <= 0 || offset < 0 {
		return nil, ErrClipNoFiles
	}
	if ctx == nil {
		ctx = context.Background()
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errClosed
	}
	if !r.locked && c.seq != r.seq {
		c.mu.Unlock()
		return nil, ErrClipChanged
	}
	c.nextStream++
	stream := c.nextStream
	ch := make(chan clipReply, 1)
	c.streams[stream] = ch
	c.mu.Unlock()
	body := make([]byte, 24, 28)
	binary.LittleEndian.PutUint32(body[0:], stream)
	binary.LittleEndian.PutUint32(body[4:], uint32(index))
	binary.LittleEndian.PutUint32(body[8:], fileContentsRange)
	binary.LittleEndian.PutUint32(body[12:], uint32(offset))
	binary.LittleEndian.PutUint32(body[16:], uint32(offset>>32))
	binary.LittleEndian.PutUint32(body[20:], uint32(n))
	if r.locked {
		body = append(body, u32(r.lockID)...)
	}
	forget := func() {
		c.mu.Lock()
		delete(c.streams, stream)
		c.mu.Unlock()
	}
	if err := c.write(cbFileContentsRequest, 0, body); err != nil {
		forget()
		return nil, err
	}
	timer := time.NewTimer(clipReadWait)
	defer timer.Stop()
	select {
	case reply, open := <-ch:
		if !open {
			return nil, errClosed
		}
		if !reply.ok {
			return nil, ErrClipChanged
		}
		return reply.data, nil
	case <-ctx.Done():
		forget()
		return nil, ctx.Err()
	case <-timer.C:
		forget()
		return nil, ErrClipTimeout
	case <-c.stop:
		return nil, errClosed
	}
}

func encodeFileList(files []ClipFile) []byte {
	out := make([]byte, 4+len(files)*fileDescriptorSize)
	binary.LittleEndian.PutUint32(out, uint32(len(files)))
	for i, f := range files {
		d := out[4+i*fileDescriptorSize : 4+(i+1)*fileDescriptorSize]
		flags := uint32(fdAttributes | fdProgressUI)
		attr := uint32(fileAttrNormal)
		if f.Dir {
			attr = fileAttrDirectory
		} else {
			flags |= fdFileSize
		}
		if !f.ModTime.IsZero() {
			flags |= fdWritesTime
			binary.LittleEndian.PutUint64(d[56:], toFileTime(f.ModTime))
		}
		binary.LittleEndian.PutUint32(d[0:], flags)
		binary.LittleEndian.PutUint32(d[36:], attr)
		if !f.Dir {
			binary.LittleEndian.PutUint32(d[64:], uint32(uint64(f.Size)>>32))
			binary.LittleEndian.PutUint32(d[68:], uint32(uint64(f.Size)))
		}
		units := utf16.Encode([]rune(f.Name))
		if len(units) > clipNameMax {
			units = units[:clipNameMax]
		}
		for j, u := range units {
			binary.LittleEndian.PutUint16(d[72+j*2:], u)
		}
	}
	return out
}

func decodeFileList(body []byte) []ClipFile {
	if len(body) < 4 {
		return nil
	}
	count := int(binary.LittleEndian.Uint32(body))
	body = body[4:]
	if count <= 0 || count > clipMaxFiles || len(body) < count*fileDescriptorSize {
		return nil
	}
	out := make([]ClipFile, 0, count)
	for i := 0; i < count; i++ {
		d := body[i*fileDescriptorSize : (i+1)*fileDescriptorSize]
		flags := binary.LittleEndian.Uint32(d[0:])
		item := ClipFile{Name: utf16Text(d[72:])}
		if flags&fdAttributes != 0 && binary.LittleEndian.Uint32(d[36:])&fileAttrDirectory != 0 {
			item.Dir = true
		}
		if !item.Dir {
			item.Size = int64(uint64(binary.LittleEndian.Uint32(d[64:]))<<32 | uint64(binary.LittleEndian.Uint32(d[68:])))
			if item.Size < 0 {
				item.Size = 0
			}
		}
		if flags&fdWritesTime != 0 {
			item.ModTime = fromFileTime(binary.LittleEndian.Uint64(d[56:]))
		}
		out = append(out, item)
	}
	return out
}

// Windows 的文件时间从 1601 年算起，单位是 100 纳秒。
const fileTimeEpoch = 116444736000000000

func toFileTime(t time.Time) uint64 {
	v := t.UnixNano()/100 + fileTimeEpoch
	if v < 0 {
		return 0
	}
	return uint64(v)
}

func fromFileTime(v uint64) time.Time {
	if v < fileTimeEpoch || v-fileTimeEpoch > 9e16 {
		return time.Time{}
	}
	return time.Unix(0, (int64(v)-fileTimeEpoch)*100).UTC()
}
