package desktop

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestRGBAFromBottomUpRGB(t *testing.T) {
	// 2x2，内存里先放底行。左下红、右下绿、左上蓝、右上白。字节顺序是 RGB。
	src := []byte{
		255, 0, 0, 255, 0, 255, 0, 255,
		0, 0, 255, 255, 255, 255, 255, 255,
	}
	got := rgbaFromRDP(src, 2, 2, 4)
	want := []byte{
		0, 0, 255, 255, 255, 255, 255, 255,
		255, 0, 0, 255, 0, 255, 0, 255,
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestLightBlueChromeIsNotSwappedToPink(t *testing.T) {
	// 把红蓝对调时，浅蓝色 (180,186,222) 会变成粉红色 (222,186,180)。
	got := rgbaFromRDP([]byte{180, 186, 222, 255}, 1, 1, 4)
	if got[0] != 180 || got[1] != 186 || got[2] != 222 || got[3] != 255 {
		t.Fatalf("got %v", got)
	}
}

func TestRGBATreatsZeroAlphaAsOpaque(t *testing.T) {
	got := rgbaFromRDP([]byte{255, 0, 0, 0}, 1, 1, 4)
	want := []byte{255, 0, 0, 255}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestRGBA16BitRed(t *testing.T) {
	got := rgbaFromRDP([]byte{0x00, 0xF8}, 1, 1, 2)
	if got[0] != 255 || got[1] != 0 || got[2] != 0 || got[3] != 255 {
		t.Fatalf("got %v", got)
	}
}

func TestPadded24BitRow(t *testing.T) {
	// 宽 1 的 24 位行会补到 4 字节。底行是蓝，顶行是红，字节顺序是 RGB。
	src := []byte{
		0, 0, 255, 0,
		255, 0, 0, 0,
	}
	got := rgbaFromRDP(src, 1, 2, 3)
	if !bytes.Equal(got[:4], []byte{255, 0, 0, 255}) || !bytes.Equal(got[4:], []byte{0, 0, 255, 255}) {
		t.Fatalf("got %v", got)
	}
}

func TestEncodeBitmapRoundTrip(t *testing.T) {
	raw, ok := encodeBitmap(Bitmap{X: 3, Y: 4, Width: 1, Height: 1, RGBA: []byte{9, 8, 7, 255}})
	if !ok || len(raw) != 12 {
		t.Fatalf("raw %v %v", ok, raw)
	}
	if binary.LittleEndian.Uint16(raw[0:]) != 3 || binary.LittleEndian.Uint16(raw[2:]) != 4 {
		t.Fatalf("pos %v", raw[:8])
	}
	if !bytes.Equal(raw[8:], []byte{9, 8, 7, 255}) {
		t.Fatalf("pix %v", raw[8:])
	}
}

func TestClampDesktopSize(t *testing.T) {
	w, h := clampSize(0, 0)
	if w != 1280 || h != 720 {
		t.Fatalf("default %d %d", w, h)
	}
	w, h = clampSize(100, 100)
	if w != 800 || h != 600 {
		t.Fatalf("min %d %d", w, h)
	}
	w, h = clampSize(4000, 4000)
	if w != 1920 || h != 1080 {
		t.Fatalf("max %d %d", w, h)
	}
}

func TestWheelFlags(t *testing.T) {
	down := wheelFlags(100)
	if down&0x0200 == 0 || down&0x0100 == 0 {
		t.Fatalf("down %x", down)
	}
	up := wheelFlags(-100)
	if up&0x0200 == 0 || up&0x0100 != 0 {
		t.Fatalf("up %x", up)
	}
	if wheelFlags(0) != 0 {
		t.Fatal("zero delta")
	}
}

func TestSealRoundTrip(t *testing.T) {
	sealed, err := seal([]byte("test-secret"), "桌面密码")
	if err != nil {
		t.Fatal(err)
	}
	if sealed == "" || sealed == "桌面密码" {
		t.Fatalf("sealed %q", sealed)
	}
	plain, err := open([]byte("test-secret"), sealed)
	if err != nil || plain != "桌面密码" {
		t.Fatalf("%q %v", plain, err)
	}
	if _, err := open([]byte("other-secret"), sealed); err == nil {
		t.Fatal("wrong key opened the password")
	}
}
