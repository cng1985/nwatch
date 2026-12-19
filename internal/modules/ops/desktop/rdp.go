package desktop

import (
	"context"
	"fmt"
	"image"
	"log"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tomatome/grdp/core"
	"github.com/tomatome/grdp/glog"
	"github.com/tomatome/grdp/protocol/nla"
	"github.com/tomatome/grdp/protocol/pdu"
	"github.com/tomatome/grdp/protocol/sec"
	"github.com/tomatome/grdp/protocol/t125"
	"github.com/tomatome/grdp/protocol/tpkt"
	"github.com/tomatome/grdp/protocol/x224"
)

func init() {
	glog.SetLogger(log.New(os.Stderr, "", log.LstdFlags))
	glog.SetLevel(glog.ERROR)
}

type rdpDialer struct{}

type rdpScreen struct {
	tpkt   *tpkt.TPKT
	pdu    *pdu.Client
	sec    *sec.Client
	clip   *clipEngine
	clipMu sync.Mutex
	asm    chanAssembler
	width  int
	height int
	done   chan struct{}
	once   sync.Once
	mu     sync.Mutex
	write  sync.Mutex
	err    error
	on     func(Bitmap)
	wait   []Bitmap
	fb     *image.RGBA
}

func (rdpDialer) Dial(ctx context.Context, target Target) (Screen, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", target.Address)
	if err != nil {
		return nil, err
	}
	domain, user := splitUser(target.Username)
	layer := tpkt.New(core.NewSocketLayer(conn), nla.NewNTLMv2(domain, user, target.Password))
	link := x224.New(layer)
	mcs := t125.NewMCSClient(link)
	security := sec.NewClient(mcs)
	client := pdu.NewClient(security)
	mcs.SetClientDesktop(uint16(target.Width), uint16(target.Height))
	security.SetUser(user)
	security.SetPwd(target.Password)
	security.SetDomain(domain)
	layer.SetFastPathListener(security)
	security.SetFastPathListener(client)
	security.SetChannelSender(mcs)

	screen := &rdpScreen{
		tpkt:   layer,
		pdu:    client,
		sec:    security,
		width:  target.Width,
		height: target.Height,
		done:   make(chan struct{}),
	}
	if target.ClipText || target.ClipFiles {
		mcs.AddChannel(clipChannelName, chanOptionInit|chanOptionEncRDP|chanOptionShow)
		screen.clip = newClipEngine(screen.sendClip, target.ClipText, target.ClipFiles)
		security.On("channel", func(name string, data []byte) {
			screen.onChannel(name, data)
		})
	}
	result := make(chan error, 1)
	var phase atomic.Int32
	fail := func(cause error) {
		if phase.CompareAndSwap(0, 2) {
			select {
			case result <- cause:
			default:
			}
			return
		}
		if phase.CompareAndSwap(1, 2) {
			screen.finish(cause)
		}
	}
	client.On("bitmap", func(rects []pdu.BitmapData) {
		screen.onBitmap(rects)
	})
	client.On("orders", func(orders []pdu.OrderPdu) {
		screen.onOrders(orders)
	})
	client.On("ready", func() {
		client.Refresh(target.Width, target.Height)
		if phase.CompareAndSwap(0, 1) {
			result <- nil
		}
	})
	client.On("error", func(cause error) {
		if cause == nil {
			cause = ErrBadLogin
		}
		fail(cause)
	})
	client.On("close", func() {
		fail(errClosed)
	})
	if err := link.Connect(); err != nil {
		_ = conn.Close()
		screen.closeClip()
		return nil, err
	}
	select {
	case err := <-result:
		if err != nil {
			_ = layer.Close()
			screen.closeClip()
			return nil, classifyLogin(err)
		}
		return screen, nil
	case <-ctx.Done():
		phase.Store(2)
		_ = layer.Close()
		screen.closeClip()
		if ctx.Err() == context.DeadlineExceeded {
			return nil, ErrTimeout
		}
		return nil, ctx.Err()
	}
}

func (s *rdpScreen) Size() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.width, s.height
}

// grow 在远程画面超出当前尺寸时扩大帧缓冲。服务器有时不按请求的分辨率画，底下的任务栏会落在外面。
func (s *rdpScreen) grow(b Bitmap) {
	if b.X < 0 || b.Y < 0 || b.Width <= 0 || b.Height <= 0 {
		return
	}
	needW := b.X + b.Width
	needH := b.Y + b.Height
	if needW <= s.width && needH <= s.height {
		return
	}
	if needW > 4096 || needH > 4096 {
		return
	}
	if needW < s.width {
		needW = s.width
	}
	if needH < s.height {
		needH = s.height
	}
	next := image.NewRGBA(image.Rect(0, 0, needW, needH))
	if s.fb != nil {
		copyRGBA(next, s.fb)
	}
	s.fb = next
	s.width = needW
	s.height = needH
}

func copyRGBA(dst, src *image.RGBA) {
	sb := src.Bounds()
	db := dst.Bounds()
	w := sb.Dx()
	if db.Dx() < w {
		w = db.Dx()
	}
	h := sb.Dy()
	if db.Dy() < h {
		h = db.Dy()
	}
	for y := 0; y < h; y++ {
		si := src.PixOffset(sb.Min.X, sb.Min.Y+y)
		di := dst.PixOffset(db.Min.X, db.Min.Y+y)
		copy(dst.Pix[di:di+w*4], src.Pix[si:si+w*4])
	}
}

// Refresh 请远程电脑把整屏重新发一遍。浏览器接上时画面往往已经画过，不重发的话开头几行会一直是空的。
func (s *rdpScreen) Refresh() {
	s.mu.Lock()
	client := s.pdu
	w, h := s.width, s.height
	s.mu.Unlock()
	if client == nil || w <= 0 || h <= 0 {
		return
	}
	s.write.Lock()
	client.Refresh(w, h)
	s.write.Unlock()
}

func (s *rdpScreen) Done() <-chan struct{} { return s.done }

func (s *rdpScreen) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *rdpScreen) Close() {
	s.mu.Lock()
	layer := s.tpkt
	s.tpkt = nil
	s.pdu = nil
	s.sec = nil
	s.mu.Unlock()
	if layer != nil {
		_ = layer.Close()
	}
	s.finish(nil)
}

// Clipboard 给出这条桌面的剪贴板。主机没有打开剪贴板时返回 nil。
func (s *rdpScreen) Clipboard() Clipboard {
	if s.clip == nil {
		return nil
	}
	return s.clip
}

func (s *rdpScreen) closeClip() {
	if s.clip != nil {
		s.clip.Close()
	}
}

func (s *rdpScreen) onChannel(name string, data []byte) {
	if s.clip == nil || strings.TrimRight(name, "\x00") != clipChannelName {
		return
	}
	msg, done, err := s.asm.add(data)
	if err != nil || !done {
		return
	}
	s.clip.Push(msg)
}

// sendClip 把一条剪贴板消息切成小段发出去。每一段单独占用写锁，传大文件时键盘鼠标不会被堵住。
func (s *rdpScreen) sendClip(msg []byte) error {
	s.clipMu.Lock()
	defer s.clipMu.Unlock()
	for _, frame := range chanFrames(msg) {
		s.mu.Lock()
		security := s.sec
		s.mu.Unlock()
		if security == nil {
			return errClosed
		}
		s.write.Lock()
		_, err := security.SendToChannel(clipChannelName, frame)
		s.write.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *rdpScreen) finish(err error) {
	s.once.Do(func() {
		if err != nil {
			s.mu.Lock()
			if s.err == nil {
				s.err = err
			}
			s.mu.Unlock()
		}
		close(s.done)
		s.closeClip()
	})
}

func (s *rdpScreen) OnUpdate(fn func(Bitmap)) {
	s.mu.Lock()
	s.on = fn
	s.wait = nil
	var full *Bitmap
	if s.fb != nil {
		full = framebufferBitmap(s.fb)
	}
	s.mu.Unlock()
	// 会话接上之前画面已经在更新。早期的小块会被丢掉，所以这里把已经拼好的整屏交出去。
	if full != nil {
		fn(*full)
	}
}

func framebufferBitmap(fb *image.RGBA) *Bitmap {
	b := fb.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	rgba := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		src := fb.PixOffset(b.Min.X, b.Min.Y+y)
		copy(rgba[y*w*4:(y+1)*w*4], fb.Pix[src:src+w*4])
	}
	return &Bitmap{X: b.Min.X, Y: b.Min.Y, Width: w, Height: h, RGBA: rgba}
}

func (s *rdpScreen) emit(b Bitmap) {
	s.mu.Lock()
	s.remember(b)
	fn := s.on
	if fn == nil {
		// 还没人接收时只靠 framebuffer 记住画面，不再丢弃开头的更新。
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	fn(b)
}

func (s *rdpScreen) remember(b Bitmap) {
	s.grow(b)
	if s.fb == nil && s.width > 0 && s.height > 0 {
		s.fb = image.NewRGBA(image.Rect(0, 0, s.width, s.height))
	}
	if s.fb == nil || b.Width <= 0 || b.Height <= 0 || len(b.RGBA) < b.Width*b.Height*4 {
		return
	}
	rect := image.Rect(b.X, b.Y, b.X+b.Width, b.Y+b.Height).Intersect(s.fb.Bounds())
	if rect.Empty() {
		return
	}
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		srcY := y - b.Y
		srcX := rect.Min.X - b.X
		si := (srcY*b.Width + srcX) * 4
		di := s.fb.PixOffset(rect.Min.X, y)
		copy(s.fb.Pix[di:di+rect.Dx()*4], b.RGBA[si:si+rect.Dx()*4])
	}
}

func (s *rdpScreen) onOrders(orders []pdu.OrderPdu) {
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("解析远程桌面绘图指令失败", "err", rec)
		}
	}()
	updates := make([]Bitmap, 0, 4)
	s.mu.Lock()
	for _, order := range orders {
		if order.Primary == nil {
			continue
		}
		switch data := order.Primary.Data.(type) {
		case *pdu.Scrblt:
			if data.Opcode != 0xCC {
				continue
			}
			if b, ok := s.moveLocked(data, order); ok {
				updates = append(updates, b)
			}
		case *pdu.Memblt:
			if b, ok := s.membltLocked(data, order); ok {
				updates = append(updates, b)
			}
		case *pdu.Dstblt:
			if b, ok := s.dstbltLocked(data, order); ok {
				updates = append(updates, b)
			}
		}
	}
	s.mu.Unlock()
	for _, b := range updates {
		s.emit(b)
	}
}

// moveLocked 按 SRCCOPY 把画面里一块矩形搬到新位置。Windows 拖动窗口时发的就是这条指令。
func (s *rdpScreen) moveLocked(scr *pdu.Scrblt, order pdu.OrderPdu) (Bitmap, bool) {
	if s.fb == nil || scr == nil || scr.Cx <= 0 || scr.Cy <= 0 {
		return Bitmap{}, false
	}
	x, y := int(scr.X), int(scr.Y)
	dst := image.Rect(x, y, x+int(scr.Cx), y+int(scr.Cy))
	if left, top, right, bottom, ok := order.BoundsRect(); ok {
		dst = dst.Intersect(image.Rect(left, top, right+1, bottom+1))
	}
	dst = dst.Intersect(s.fb.Bounds())
	if dst.Empty() {
		return Bitmap{}, false
	}
	srcX := int(scr.Srcx) + dst.Min.X - x
	srcY := int(scr.Srcy) + dst.Min.Y - y
	tmp := make([]byte, dst.Dx()*dst.Dy()*4)
	bounds := s.fb.Bounds()
	for row := 0; row < dst.Dy(); row++ {
		sy := srcY + row
		for col := 0; col < dst.Dx(); col++ {
			sx := srcX + col
			di := (row*dst.Dx() + col) * 4
			if sx < bounds.Min.X || sy < bounds.Min.Y || sx >= bounds.Max.X || sy >= bounds.Max.Y {
				continue
			}
			si := s.fb.PixOffset(sx, sy)
			copy(tmp[di:di+4], s.fb.Pix[si:si+4])
		}
	}
	for row := 0; row < dst.Dy(); row++ {
		di := s.fb.PixOffset(dst.Min.X, dst.Min.Y+row)
		copy(s.fb.Pix[di:di+dst.Dx()*4], tmp[row*dst.Dx()*4:(row+1)*dst.Dx()*4])
	}
	return Bitmap{X: dst.Min.X, Y: dst.Min.Y, Width: dst.Dx(), Height: dst.Dy(), RGBA: tmp}, true
}

func (s *rdpScreen) dstbltLocked(d *pdu.Dstblt, order pdu.OrderPdu) (Bitmap, bool) {
	x, y, w, h, opcode := d.Fill()
	if w <= 0 || h <= 0 {
		return Bitmap{}, false
	}
	var pix byte
	switch opcode {
	case 0x00:
		pix = 0
	case 0xFF:
		pix = 255
	default:
		return Bitmap{}, false
	}
	rect := clipOrder(image.Rect(x, y, x+w, y+h), order)
	if s.fb != nil {
		rect = rect.Intersect(s.fb.Bounds())
	} else if s.width > 0 && s.height > 0 {
		rect = rect.Intersect(image.Rect(0, 0, s.width, s.height))
	}
	if rect.Empty() {
		return Bitmap{}, false
	}
	out := make([]byte, rect.Dx()*rect.Dy()*4)
	for i := 0; i < len(out); i += 4 {
		out[i], out[i+1], out[i+2], out[i+3] = pix, pix, pix, 255
	}
	return Bitmap{X: rect.Min.X, Y: rect.Min.Y, Width: rect.Dx(), Height: rect.Dy(), RGBA: out}, true
}

func (s *rdpScreen) membltLocked(m *pdu.Memblt, order pdu.OrderPdu) (Bitmap, bool) {
	if m == nil || m.Cx <= 0 || m.Cy <= 0 || (m.Opcode != 0 && m.Opcode != 0xCC) {
		return Bitmap{}, false
	}
	cw, ch, bits, compressed, stream, ok := m.Snap()
	if !ok {
		return Bitmap{}, false
	}
	bpp := bits / 8
	if bpp <= 0 || bpp > 4 {
		return Bitmap{}, false
	}
	var rgba []byte
	if compressed {
		// 压缩过的缓存位图解开后已经是自上而下。
		rgba = rgbaFromTopDown(core.Decompress(stream, cw, ch, bpp), cw, ch, bpp)
	} else {
		// 没压缩的缓存位图和普通位图一样，自底向上。
		rgba = rgbaFromRDP(stream, cw, ch, bpp)
	}
	if rgba == nil {
		return Bitmap{}, false
	}
	src := image.Rect(int(m.Srcx), int(m.Srcy), int(m.Srcx)+int(m.Cx), int(m.Srcy)+int(m.Cy))
	src = src.Intersect(image.Rect(0, 0, cw, ch))
	if src.Empty() {
		return Bitmap{}, false
	}
	dstX := int(m.X) + src.Min.X - int(m.Srcx)
	dstY := int(m.Y) + src.Min.Y - int(m.Srcy)
	out := make([]byte, src.Dx()*src.Dy()*4)
	for row := 0; row < src.Dy(); row++ {
		si := ((src.Min.Y+row)*cw + src.Min.X) * 4
		copy(out[row*src.Dx()*4:(row+1)*src.Dx()*4], rgba[si:si+src.Dx()*4])
	}
	full := image.Rect(dstX, dstY, dstX+src.Dx(), dstY+src.Dy())
	dst := clipOrder(full, order)
	if s.fb != nil {
		dst = dst.Intersect(s.fb.Bounds())
	} else if s.width > 0 && s.height > 0 {
		dst = dst.Intersect(image.Rect(0, 0, s.width, s.height))
	}
	if dst.Empty() {
		return Bitmap{}, false
	}
	if dst == full {
		return Bitmap{X: dstX, Y: dstY, Width: src.Dx(), Height: src.Dy(), RGBA: out}, true
	}
	ox := dst.Min.X - full.Min.X
	oy := dst.Min.Y - full.Min.Y
	w, h := dst.Dx(), dst.Dy()
	cropped := make([]byte, w*h*4)
	for row := 0; row < h; row++ {
		si := ((oy+row)*src.Dx() + ox) * 4
		copy(cropped[row*w*4:(row+1)*w*4], out[si:si+w*4])
	}
	return Bitmap{X: dst.Min.X, Y: dst.Min.Y, Width: w, Height: h, RGBA: cropped}, true
}

// clipOrder 按绘图指令自带的裁剪框切开矩形。没有裁剪框时原样返回。
func clipOrder(dst image.Rectangle, order pdu.OrderPdu) image.Rectangle {
	left, top, right, bottom, ok := order.BoundsRect()
	if !ok {
		return dst
	}
	return dst.Intersect(image.Rect(left, top, right+1, bottom+1))
}

func (s *rdpScreen) onBitmap(rects []pdu.BitmapData) {
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("解析远程桌面画面失败", "err", rec)
		}
	}()
	for _, rect := range rects {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					head := rect.BitmapDataStream
					if len(head) > 16 {
						head = head[:16]
					}
					slog.Error("位图解码失败", "x", rect.DestLeft, "y", rect.DestTop, "w", rect.Width, "h", rect.Height, "bpp", rect.BitsPerPixel, "flags", rect.Flags, "n", len(rect.BitmapDataStream), "head", fmt.Sprintf("%x", head), "err", rec)
				}
			}()
			b := convertBitmap(rect)
			if b.Width == 0 || b.Height == 0 {
				return
			}
			s.emit(b)
		}()
	}
}

func convertBitmap(rect pdu.BitmapData) Bitmap {
	w := int(rect.Width)
	h := int(rect.Height)
	if w <= 0 {
		w = int(rect.DestRight) - int(rect.DestLeft) + 1
	}
	if h <= 0 {
		h = int(rect.DestBottom) - int(rect.DestTop) + 1
	}
	bpp := bytesPerPixel(rect.BitsPerPixel)
	if w <= 0 || h <= 0 || bpp == 0 {
		return Bitmap{}
	}
	data := rect.BitmapDataStream
	if rect.IsCompress() {
		data = core.Decompress(data, w, h, bpp)
	}
	rgba := rgbaFromRDP(data, w, h, bpp)
	if rgba == nil {
		return Bitmap{}
	}
	return Bitmap{X: int(rect.DestLeft), Y: int(rect.DestTop), Width: w, Height: h, RGBA: rgba}
}

func (s *rdpScreen) Move(x, y int) {
	s.send(pdu.INPUT_EVENT_MOUSE, &pdu.PointerEvent{
		PointerFlags: pdu.PTRFLAGS_MOVE,
		XPos:         uint16(clampCoord(x, s.width)),
		YPos:         uint16(clampCoord(y, s.height)),
	})
}

func (s *rdpScreen) Mouse(x, y, button int, down bool) {
	s.send(pdu.INPUT_EVENT_MOUSE, &pdu.PointerEvent{
		PointerFlags: buttonFlags(button, down),
		XPos:         uint16(clampCoord(x, s.width)),
		YPos:         uint16(clampCoord(y, s.height)),
	})
}

func (s *rdpScreen) Wheel(x, y, delta int) {
	flags := wheelFlags(delta)
	if flags == 0 {
		return
	}
	s.send(pdu.INPUT_EVENT_MOUSE, &pdu.PointerEvent{
		PointerFlags: flags,
		XPos:         uint16(clampCoord(x, s.width)),
		YPos:         uint16(clampCoord(y, s.height)),
	})
}

func (s *rdpScreen) Key(code int, down, extended bool) {
	if code < 0 || code > 0xFF {
		return
	}
	ev := &pdu.ScancodeKeyEvent{KeyCode: uint16(code)}
	if !down {
		ev.KeyboardFlags |= pdu.KBDFLAGS_RELEASE
	}
	if extended {
		ev.KeyboardFlags |= pdu.KBDFLAGS_EXTENDED
	}
	s.send(pdu.INPUT_EVENT_SCANCODE, ev)
}

func (s *rdpScreen) Attention() {
	s.Key(0x1D, true, false)
	s.Key(0x38, true, false)
	s.Key(0x53, true, true)
	s.Key(0x53, false, true)
	s.Key(0x38, false, false)
	s.Key(0x1D, false, false)
}

func (s *rdpScreen) send(kind uint16, ev pdu.InputEventsInterface) {
	if ev == nil {
		return
	}
	s.mu.Lock()
	client := s.pdu
	s.mu.Unlock()
	if client == nil {
		return
	}
	s.write.Lock()
	defer s.write.Unlock()
	client.SendInputEvents(kind, []pdu.InputEventsInterface{ev})
}

func buttonFlags(button int, down bool) uint16 {
	var flags uint16
	if down {
		flags |= pdu.PTRFLAGS_DOWN
	}
	switch button {
	case 0:
		flags |= pdu.PTRFLAGS_BUTTON1
	case 2:
		flags |= pdu.PTRFLAGS_BUTTON2
	case 1:
		flags |= pdu.PTRFLAGS_BUTTON3
	default:
		flags |= pdu.PTRFLAGS_MOVE
	}
	return flags
}

func wheelFlags(delta int) uint16 {
	if delta == 0 {
		return 0
	}
	neg := delta > 0
	step := delta
	if step < 0 {
		step = -step
	}
	notches := (step + 50) / 100
	if notches < 1 {
		notches = 1
	}
	if notches > 2 {
		notches = 2
	}
	flags := pdu.PTRFLAGS_WHEEL | uint16(notches*120)
	if neg {
		flags |= pdu.PTRFLAGS_WHEEL_NEGATIVE
	}
	return flags
}

func splitUser(raw string) (domain, user string) {
	raw = strings.TrimSpace(raw)
	if i := strings.IndexAny(raw, `\/`); i >= 0 {
		return raw[:i], raw[i+1:]
	}
	return "", raw
}

func loginUser(domain, username string) string {
	username = strings.TrimSpace(username)
	domain = strings.TrimSpace(domain)
	if domain == "" || strings.ContainsAny(username, `\/`) {
		return username
	}
	return domain + `\` + username
}

func joinHost(address string, port int) string {
	if port <= 0 {
		port = 3389
	}
	return net.JoinHostPort(address, strconv.Itoa(port))
}

func classifyLogin(err error) error {
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "logon") || strings.Contains(msg, "authentication") || strings.Contains(msg, "credssp") || strings.Contains(msg, "0xc000006") || strings.Contains(msg, "nla") {
		return ErrBadLogin
	}
	return err
}

func clampSize(w, h int) (int, int) {
	if w <= 0 {
		w = 1280
	}
	if h <= 0 {
		h = 720
	}
	if w < 800 {
		w = 800
	}
	if h < 600 {
		h = 600
	}
	if w > 1920 {
		w = 1920
	}
	if h > 1080 {
		h = 1080
	}
	if w%2 != 0 {
		w--
	}
	if h%2 != 0 {
		h--
	}
	return w, h
}
