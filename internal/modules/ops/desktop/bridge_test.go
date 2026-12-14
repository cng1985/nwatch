package desktop

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

type fakeScreen struct {
	w, h  int
	mu    sync.Mutex
	on    func(Bitmap)
	done  chan struct{}
	once  sync.Once
	moves []int
	keys  []int
	cads  int
}

func newFakeScreen(w, h int) *fakeScreen {
	return &fakeScreen{w: w, h: h, done: make(chan struct{})}
}

func (f *fakeScreen) Size() (int, int)         { return f.w, f.h }
func (f *fakeScreen) Done() <-chan struct{}    { return f.done }
func (f *fakeScreen) Err() error               { return nil }
func (f *fakeScreen) Close()                   { f.once.Do(func() { close(f.done) }) }
func (f *fakeScreen) OnUpdate(fn func(Bitmap)) { f.mu.Lock(); f.on = fn; f.mu.Unlock() }
func (f *fakeScreen) Move(x, y int)            { f.mu.Lock(); f.moves = append(f.moves, x, y); f.mu.Unlock() }
func (f *fakeScreen) Mouse(x, y, button int, down bool) {
	f.mu.Lock()
	f.moves = append(f.moves, x, y, button)
	f.mu.Unlock()
}
func (f *fakeScreen) Wheel(int, int, int) {}
func (f *fakeScreen) Key(code int, _ bool, _ bool) {
	f.mu.Lock()
	f.keys = append(f.keys, code)
	f.mu.Unlock()
}
func (f *fakeScreen) Attention() { f.mu.Lock(); f.cads++; f.mu.Unlock() }
func (f *fakeScreen) push(b Bitmap) {
	f.mu.Lock()
	fn := f.on
	f.mu.Unlock()
	if fn != nil {
		fn(b)
	}
}

type dialFunc func(context.Context, Target) (Screen, error)

func (f dialFunc) Dial(ctx context.Context, target Target) (Screen, error) {
	return f(ctx, target)
}

func TestStreamPaintsAndForwardsInput(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "desktop.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&Host{}); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	secret := []byte("test-secret")
	sealed, err := seal(secret, "pw-desktop")
	if err != nil {
		t.Fatal(err)
	}
	host := Host{Name: "办公机", Address: "10.0.0.8", Port: 3389, Username: "administrator", Domain: "CORP", PasswordEnc: sealed}
	if err := repo.SaveHost(&host); err != nil {
		t.Fatal(err)
	}
	screen := newFakeScreen(32, 32)
	var got Target
	hub := NewHubWithDialer(Options{Enabled: true, IdleTimeout: time.Minute, MaxLifetime: time.Hour, MaxSessions: 2}, repo, secret, dialFunc(func(_ context.Context, target Target) (Screen, error) {
		got = target
		return screen, nil
	}))
	t.Cleanup(hub.Close)
	id, ticket, err := hub.Open(context.Background(), host, "admin", "", 32, 32)
	if err != nil {
		t.Fatal(err)
	}
	if got.Username != `CORP\administrator` || got.Password != "pw-desktop" || !strings.HasSuffix(got.Address, ":3389") {
		t.Fatalf("dial target %+v", got)
	}
	screen.push(Bitmap{X: 1, Y: 2, Width: 1, Height: 1, RGBA: []byte{1, 2, 3, 255}})

	engine := gin.New()
	ctl := NewController(NewResource(hub), hub)
	api := engine.Group("/api")
	ctl.RegisterRoutes(api, api)
	srv := httptest.NewServer(engine)
	t.Cleanup(srv.Close)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/desktop/ws?ticket=" + ticket
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, ready, err := conn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	var head map[string]any
	if err := json.Unmarshal(ready, &head); err != nil || head["type"] != "ready" || head["width"] != float64(32) {
		t.Fatalf("ready %s", ready)
	}
	found := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !found {
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		kind, payload, err := conn.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if kind != websocket.BinaryMessage || len(payload) < 12 {
			continue
		}
		x := int(binary.LittleEndian.Uint16(payload[0:]))
		y := int(binary.LittleEndian.Uint16(payload[2:]))
		w := int(binary.LittleEndian.Uint16(payload[4:]))
		h := int(binary.LittleEndian.Uint16(payload[6:]))
		if x == 1 && y == 2 && w == 1 && h == 1 && bytesEqual(payload[8:], []byte{1, 2, 3, 255}) {
			found = true
		}
		if w == 32 && len(payload) >= 8+32*32*4 {
			off := 8 + (2*32+1)*4
			if bytesEqual(payload[off:off+4], []byte{1, 2, 3, 255}) {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("bitmap was not forwarded")
	}
	if err := conn.WriteJSON(map[string]any{"type": "mouse", "x": 4, "y": 5, "button": 0, "down": true}); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteJSON(map[string]any{"type": "key", "code": 30, "down": true}); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteJSON(map[string]any{"type": "cad"}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		screen.mu.Lock()
		defer screen.mu.Unlock()
		return len(screen.moves) >= 3 && len(screen.keys) > 0 && screen.cads == 1
	})
	if _, err := hub.Redeem(ticket); err == nil {
		t.Fatal("ticket was reused")
	}
	if err := hub.CloseSession(id); err != nil {
		t.Fatal(err)
	}
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func waitUntil(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for input")
}
