package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"image"
	"io"
	"log/slog"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Bitmap 是一块已经转成 RGBA 的画面，坐标从左上角算起。
type Bitmap struct {
	X, Y, Width, Height int
	RGBA                []byte
}

// Target 是一次 RDP 连接要去的地方。
type Target struct {
	Address  string
	Username string
	Password string
	Width    int
	Height   int
	// ClipText 和 ClipFiles 决定要不要接上剪贴板里的文字和文件。
	ClipText  bool
	ClipFiles bool
}

// Screen 是一条已经登录的远程桌面。
type Screen interface {
	Size() (int, int)
	Close()
	Done() <-chan struct{}
	Err() error
	OnUpdate(func(Bitmap))
	Move(x, y int)
	Mouse(x, y, button int, down bool)
	Wheel(x, y, delta int)
	Key(code int, down, extended bool)
	Attention()
}

// Refresher 能请远程电脑把整屏重新画一遍。画面连接晚于第一帧时用得上。
type Refresher interface {
	Refresh()
}

// Dialer 打开一条远程桌面。
type Dialer interface {
	Dial(ctx context.Context, target Target) (Screen, error)
}

// Options 是远程桌面会话的运行参数。
type Options struct {
	Enabled     bool
	IdleTimeout time.Duration
	MaxLifetime time.Duration
	MaxSessions int
	TicketTTL   time.Duration
	// Clipboard 打开文字剪贴板，FileTransfer 打开文件上传和下载。
	Clipboard    bool
	FileTransfer bool
	// TransferDir 是上传文件的暂存目录。MaxUpload 是单个文件的上限，单位字节。
	TransferDir string
	MaxUpload   int64
}

type issued struct {
	sessionID string
	exp       time.Time
	download  bool
	index     int
	user      string
}

type viewer struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (v *viewer) Write(kind int, data []byte) error {
	if v == nil || v.conn == nil {
		return io.ErrClosedPipe
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	_ = v.conn.SetWriteDeadline(time.Now().Add(20 * time.Second))
	return v.conn.WriteMessage(kind, data)
}

func (v *viewer) Close() {
	if v == nil || v.conn == nil {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	_ = v.conn.Close()
}

type live struct {
	id      string
	hostID  uint
	owner   string
	screen  Screen
	width   int
	height  int
	fb      *image.RGBA
	dirty   []image.Rectangle
	wake    chan struct{}
	created time.Time
	touch   time.Time
	mu      sync.Mutex
	closed  bool
	viewGen int
	view    *viewer

	clip      Clipboard
	clipText  bool
	clipFiles bool
	events    chan []byte
	filesMsg  []byte
	uploads   map[string]*upload
	dir       string
	// staged 是这条会话暂存的上传文件总量，stageLimit 是它的上限。
	staged     int64
	stageLimit int64
}

// Hub 管理已经打开的远程桌面。
type Hub struct {
	opts     Options
	repo     *Repository
	secret   []byte
	dialer   Dialer
	mu       sync.Mutex
	sessions map[string]*live
	pending  map[string]time.Time
	tickets  map[string]issued
	stop     chan struct{}
	once     sync.Once
}

func NewHub(opts Options, repo *Repository, secret []byte) *Hub {
	return NewHubWithDialer(opts, repo, secret, rdpDialer{})
}

func NewHubWithDialer(opts Options, repo *Repository, secret []byte, dialer Dialer) *Hub {
	if opts.IdleTimeout <= 0 {
		opts.IdleTimeout = 15 * time.Minute
	}
	if opts.MaxLifetime <= 0 {
		opts.MaxLifetime = 4 * time.Hour
	}
	if opts.MaxSessions <= 0 {
		opts.MaxSessions = 8
	}
	if opts.TicketTTL <= 0 {
		opts.TicketTTL = 30 * time.Second
	}
	if dialer == nil {
		dialer = rdpDialer{}
	}
	if opts.TransferDir != "" {
		// 上一次运行留下的暂存文件已经没有会话在用。
		_ = os.RemoveAll(opts.TransferDir)
	}
	h := &Hub{
		opts:     opts,
		repo:     repo,
		secret:   append([]byte(nil), secret...),
		dialer:   dialer,
		sessions: map[string]*live{},
		pending:  map[string]time.Time{},
		tickets:  map[string]issued{},
		stop:     make(chan struct{}),
	}
	go h.sweep()
	return h
}

func (h *Hub) Enabled() bool { return h != nil && h.opts.Enabled }

func (h *Hub) Close() {
	if h == nil {
		return
	}
	h.once.Do(func() {
		close(h.stop)
		h.mu.Lock()
		all := h.sessions
		h.sessions = map[string]*live{}
		h.pending = map[string]time.Time{}
		h.tickets = map[string]issued{}
		h.mu.Unlock()
		for _, item := range all {
			item.close()
		}
	})
}

func (h *Hub) sweep() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-h.stop:
			return
		case <-ticker.C:
			h.expire()
		}
	}
}

func (h *Hub) expire() {
	now := time.Now()
	h.mu.Lock()
	var drop []*live
	for id, item := range h.sessions {
		item.mu.Lock()
		idle := now.Sub(item.touch) > h.opts.IdleTimeout
		life := now.Sub(item.created) > h.opts.MaxLifetime
		item.mu.Unlock()
		if idle || life {
			delete(h.sessions, id)
			drop = append(drop, item)
		}
	}
	for id, at := range h.pending {
		if now.Sub(at) > 30*time.Second {
			delete(h.pending, id)
		}
	}
	for id, item := range h.tickets {
		if now.After(item.exp) {
			delete(h.tickets, id)
		}
	}
	h.mu.Unlock()
	for _, item := range drop {
		slog.Info("远程桌面已超时", "session", item.id)
		item.close()
	}
}

func (h *Hub) DropHost(id uint) {
	h.mu.Lock()
	var ids []string
	for sid, item := range h.sessions {
		if item.hostID == id {
			ids = append(ids, sid)
		}
	}
	h.mu.Unlock()
	for _, sid := range ids {
		h.finish(sid)
	}
}

// Open 登录一台已保存的主机，并给出一次性连接票据。
func (h *Hub) Open(ctx context.Context, host Host, owner, password string, width, height int) (string, string, error) {
	if !h.opts.Enabled {
		return "", "", ErrDisabled
	}
	if password == "" {
		opened, err := open(h.secret, host.PasswordEnc)
		if err != nil {
			return "", "", ErrSecret
		}
		password = opened
	}
	if password == "" {
		return "", "", ErrNoPassword
	}
	id, err := h.reserve()
	if err != nil {
		return "", "", err
	}
	screen, err := h.dialer.Dial(ctx, Target{
		Address:   joinHost(host.Address, host.Port),
		Username:  loginUser(host.Domain, host.Username),
		Password:  password,
		Width:     width,
		Height:    height,
		ClipText:  h.opts.Clipboard,
		ClipFiles: h.opts.FileTransfer,
	})
	if err != nil {
		h.cancel(id)
		return "", "", err
	}
	w, hgt := screen.Size()
	if w <= 0 || hgt <= 0 {
		w, hgt = width, height
	}
	now := time.Now()
	item := &live{
		id:      id,
		hostID:  host.ID,
		owner:   owner,
		screen:  screen,
		width:   w,
		height:  hgt,
		fb:      image.NewRGBA(image.Rect(0, 0, w, hgt)),
		wake:    make(chan struct{}, 1),
		created: now,
		touch:   now,
		events:  make(chan []byte, 16),
	}
	if holder, ok := screen.(interface{ Clipboard() Clipboard }); ok && (h.opts.Clipboard || h.opts.FileTransfer) {
		if clip := holder.Clipboard(); clip != nil {
			item.clip = clip
			item.clipText = h.opts.Clipboard
			item.clipFiles = h.opts.FileTransfer
			clip.OnEvent(item.onClip)
		}
	}
	screen.OnUpdate(item.paint)
	h.mu.Lock()
	delete(h.pending, id)
	if !h.opts.Enabled {
		h.mu.Unlock()
		item.close()
		return "", "", ErrDisabled
	}
	h.sessions[id] = item
	ticket := h.issueLocked(id)
	h.mu.Unlock()
	go func() {
		<-screen.Done()
		h.finish(id)
	}()
	slog.Info("远程桌面已打开", "user", owner, "host", host.Address, "session", id)
	return id, ticket, nil
}

func (h *Hub) reserve() (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.opts.Enabled {
		return "", ErrDisabled
	}
	if len(h.sessions)+len(h.pending) >= h.opts.MaxSessions {
		return "", ErrBusy
	}
	id := newID()
	h.pending[id] = time.Now()
	return id, nil
}

func (h *Hub) cancel(id string) {
	h.mu.Lock()
	delete(h.pending, id)
	h.mu.Unlock()
}

func (h *Hub) finish(id string) {
	h.mu.Lock()
	item := h.sessions[id]
	delete(h.sessions, id)
	h.mu.Unlock()
	if item == nil {
		return
	}
	slog.Info("远程桌面已关闭", "session", id, "user", item.owner)
	item.close()
}

func (h *Hub) Get(id string) (*live, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	item := h.sessions[id]
	if item == nil {
		return nil, ErrNotFound
	}
	return item, nil
}

func (h *Hub) CloseSession(id string) error {
	h.mu.Lock()
	item := h.sessions[id]
	h.mu.Unlock()
	if item == nil {
		return ErrNotFound
	}
	h.finish(id)
	return nil
}

func (h *Hub) Issue(id string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sessions[id] == nil {
		return "", ErrNotFound
	}
	return h.issueLocked(id), nil
}

func (h *Hub) issueLocked(sessionID string) string {
	now := time.Now()
	for id, item := range h.tickets {
		if now.After(item.exp) {
			delete(h.tickets, id)
		}
	}
	token := newID()
	h.tickets[token] = issued{sessionID: sessionID, exp: now.Add(h.opts.TicketTTL)}
	return token
}

// IssueDownload 给一次文件下载发票据。浏览器直接打开下载地址，带不上登录令牌。
func (h *Hub) IssueDownload(id string, index int, user string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sessions[id] == nil {
		return "", ErrNotFound
	}
	token := h.issueLocked(id)
	item := h.tickets[token]
	item.download = true
	item.index = index
	item.user = user
	h.tickets[token] = item
	return token, nil
}

// RedeemDownload 兑换下载票据，返回会话、要下载的那一项和申请票据的用户。
func (h *Hub) RedeemDownload(token string) (string, int, string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	item, ok := h.tickets[token]
	if !ok || !item.download || time.Now().After(item.exp) {
		if ok && !item.download {
			return "", 0, "", ErrNotFound
		}
		delete(h.tickets, token)
		return "", 0, "", ErrNotFound
	}
	delete(h.tickets, token)
	if h.sessions[item.sessionID] == nil {
		return "", 0, "", ErrNotFound
	}
	return item.sessionID, item.index, item.user, nil
}

func (h *Hub) Redeem(token string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	item, ok := h.tickets[token]
	if ok && item.download {
		return "", ErrNotFound
	}
	if !ok || time.Now().After(item.exp) {
		delete(h.tickets, token)
		return "", ErrNotFound
	}
	delete(h.tickets, token)
	if h.sessions[item.sessionID] == nil {
		return "", ErrNotFound
	}
	return item.sessionID, nil
}

func (s *live) Size() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.width, s.height
}

// growLocked 接住超出当前画面的更新。调用方已经拿着锁。
func (s *live) growLocked(b Bitmap) {
	if s.fb == nil || b.X < 0 || b.Y < 0 || b.Width <= 0 || b.Height <= 0 {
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
	copyRGBA(next, s.fb)
	s.fb = next
	s.width = needW
	s.height = needH
	s.dirty = []image.Rectangle{next.Bounds()}
}

func (s *live) close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	view := s.view
	s.view = nil
	screen := s.screen
	dir := s.dir
	s.mu.Unlock()
	if view != nil {
		view.Close()
	}
	if screen != nil {
		screen.Close()
	}
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

func (s *live) paint(b Bitmap) {
	if b.Width <= 0 || b.Height <= 0 || len(b.RGBA) < b.Width*b.Height*4 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.fb == nil {
		return
	}
	s.touch = time.Now()
	s.growLocked(b)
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
	if len(s.dirty) >= 400 {
		box := s.dirty[0]
		for _, item := range s.dirty[1:] {
			box = box.Union(item)
		}
		s.dirty = []image.Rectangle{box.Union(rect).Intersect(s.fb.Bounds())}
	} else {
		s.dirty = append(s.dirty, rect)
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *live) snapshot() []Bitmap {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fb == nil {
		return nil
	}
	s.dirty = nil
	return sliceFB(s.fb)
}

// painted 表示每一行都已经画过。重连时远程电脑常常先补下半屏，上沿要等整屏重画才会到。
func (s *live) painted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fb == nil {
		return false
	}
	w := s.fb.Bounds().Dx()
	for y := 0; y < s.fb.Bounds().Dy(); y++ {
		rowPainted := false
		for x := 0; x < w; x += 8 {
			if s.fb.Pix[s.fb.PixOffset(x, y)+3] != 0 {
				rowPainted = true
				break
			}
		}
		if !rowPainted {
			return false
		}
	}
	return true
}

// waitPainted 等到整屏都画上，最多等一会儿。等不到也继续，后面的更新还会再画。
func (s *live) waitPainted(timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if s.painted() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (s *live) takeDirty() []Bitmap {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fb == nil || len(s.dirty) == 0 {
		return nil
	}
	out := make([]Bitmap, 0, len(s.dirty))
	for _, rect := range coalesceDirty(s.dirty) {
		rect = rect.Intersect(s.fb.Bounds())
		if rect.Empty() {
			continue
		}
		w, h := rect.Dx(), rect.Dy()
		rgba := make([]byte, w*h*4)
		for row := 0; row < h; row++ {
			si := s.fb.PixOffset(rect.Min.X, rect.Min.Y+row)
			copy(rgba[row*w*4:(row+1)*w*4], s.fb.Pix[si:si+w*4])
		}
		out = append(out, Bitmap{X: rect.Min.X, Y: rect.Min.Y, Width: w, Height: h, RGBA: rgba})
	}
	s.dirty = nil
	return out
}

// coalesceDirty 把同一行里挨着的小块拼成一条，再把上下相接、左右对齐的条拼成一块。
// 这样一帧画面一次贴上，而不是几十个小方块先后闪出来。
func coalesceDirty(rects []image.Rectangle) []image.Rectangle {
	if len(rects) <= 1 {
		return rects
	}
	sort.Slice(rects, func(i, j int) bool {
		if rects[i].Min.Y != rects[j].Min.Y {
			return rects[i].Min.Y < rects[j].Min.Y
		}
		if rects[i].Max.Y != rects[j].Max.Y {
			return rects[i].Max.Y < rects[j].Max.Y
		}
		return rects[i].Min.X < rects[j].Min.X
	})
	rows := make([]image.Rectangle, 0, len(rects))
	rows = append(rows, rects[0])
	for _, rect := range rects[1:] {
		last := &rows[len(rows)-1]
		if rect.Min.Y == last.Min.Y && rect.Max.Y == last.Max.Y && rect.Min.X <= last.Max.X {
			if rect.Max.X > last.Max.X {
				last.Max.X = rect.Max.X
			}
			continue
		}
		rows = append(rows, rect)
	}
	out := make([]image.Rectangle, 0, len(rows))
	out = append(out, rows[0])
	for _, rect := range rows[1:] {
		last := &out[len(out)-1]
		if rect.Min.X == last.Min.X && rect.Max.X == last.Max.X && rect.Min.Y <= last.Max.Y {
			if rect.Max.Y > last.Max.Y {
				last.Max.Y = rect.Max.Y
			}
			continue
		}
		out = append(out, rect)
	}
	return out
}

func sliceFB(fb *image.RGBA) []Bitmap {
	bounds := fb.Bounds()
	const strip = 64
	var out []Bitmap
	for y := bounds.Min.Y; y < bounds.Max.Y; y += strip {
		h := strip
		if y+h > bounds.Max.Y {
			h = bounds.Max.Y - y
		}
		w := bounds.Dx()
		rgba := make([]byte, w*h*4)
		for row := 0; row < h; row++ {
			si := fb.PixOffset(bounds.Min.X, y+row)
			copy(rgba[row*w*4:(row+1)*w*4], fb.Pix[si:si+w*4])
		}
		out = append(out, Bitmap{X: bounds.Min.X, Y: y, Width: w, Height: h, RGBA: rgba})
	}
	return out
}

func (s *live) attach(conn *websocket.Conn) (int, *viewer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, nil
	}
	old := s.view
	s.viewGen++
	s.view = &viewer{conn: conn}
	s.touch = time.Now()
	gen := s.viewGen
	view := s.view
	if old != nil {
		go old.Close()
	}
	return gen, view
}

func (s *live) detach(gen int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.viewGen == gen {
		s.view = nil
	}
}

func (s *live) current(gen int) *viewer {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.viewGen != gen {
		return nil
	}
	return s.view
}

type clientMsg struct {
	Type     string `json:"type"`
	X        int    `json:"x"`
	Y        int    `json:"y"`
	Button   int    `json:"button"`
	Down     bool   `json:"down"`
	Delta    int    `json:"delta"`
	Code     int    `json:"code"`
	Extended bool   `json:"extended"`
	Text     string `json:"text"`
}

func (s *live) handle(msg clientMsg) {
	s.mu.Lock()
	if s.closed || s.screen == nil {
		s.mu.Unlock()
		return
	}
	screen := s.screen
	s.touch = time.Now()
	w, h := s.width, s.height
	clip := s.clip
	text := s.clipText
	s.mu.Unlock()
	if msg.Type == "clip" {
		// 等远程确认后再返回，紧跟着的粘贴按键才能拿到这段文字。
		if clip == nil || !text {
			return
		}
		if err := clip.SetText(msg.Text); err != nil {
			note, _ := json.Marshal(map[string]any{"type": "notice", "message": err.Error()})
			s.queue(note)
		}
		return
	}
	x := clampCoord(msg.X, w)
	y := clampCoord(msg.Y, h)
	switch msg.Type {
	case "ping":
	case "move":
		screen.Move(x, y)
	case "mouse":
		screen.Mouse(x, y, msg.Button, msg.Down)
	case "wheel":
		screen.Wheel(x, y, msg.Delta)
	case "key":
		screen.Key(msg.Code, msg.Down, msg.Extended)
	case "cad":
		screen.Attention()
	}
}

func clampCoord(v, max int) int {
	if v < 0 {
		return 0
	}
	if max > 0 && v >= max {
		return max - 1
	}
	return v
}

func newID() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
