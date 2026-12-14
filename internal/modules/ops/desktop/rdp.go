package desktop

import (
	"context"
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
	width  int
	height int
	done   chan struct{}
	once   sync.Once
	mu     sync.Mutex
	write  sync.Mutex
	err    error
	on     func(Bitmap)
	wait   []Bitmap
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
		width:  target.Width,
		height: target.Height,
		done:   make(chan struct{}),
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
	client.On("ready", func() {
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
		return nil, err
	}
	select {
	case err := <-result:
		if err != nil {
			_ = layer.Close()
			return nil, classifyLogin(err)
		}
		return screen, nil
	case <-ctx.Done():
		phase.Store(2)
		_ = layer.Close()
		if ctx.Err() == context.DeadlineExceeded {
			return nil, ErrTimeout
		}
		return nil, ctx.Err()
	}
}

func (s *rdpScreen) Size() (int, int) { return s.width, s.height }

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
	s.mu.Unlock()
	if layer != nil {
		_ = layer.Close()
	}
	s.finish(nil)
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
	})
}

func (s *rdpScreen) OnUpdate(fn func(Bitmap)) {
	s.mu.Lock()
	s.on = fn
	pending := s.wait
	s.wait = nil
	s.mu.Unlock()
	for _, item := range pending {
		fn(item)
	}
}

func (s *rdpScreen) emit(b Bitmap) {
	s.mu.Lock()
	fn := s.on
	if fn == nil {
		s.wait = append(s.wait, b)
		if len(s.wait) > 64 {
			s.wait = s.wait[len(s.wait)-64:]
		}
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	fn(b)
}

func (s *rdpScreen) onBitmap(rects []pdu.BitmapData) {
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("解析远程桌面画面失败", "err", rec)
		}
	}()
	for _, rect := range rects {
		b := convertBitmap(rect)
		if b.Width == 0 || b.Height == 0 {
			continue
		}
		s.emit(b)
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
