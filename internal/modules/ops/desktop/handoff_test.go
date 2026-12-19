package desktop

import "testing"

func TestOnUpdateReplaysTheTopOfTheScreen(t *testing.T) {
	screen := &rdpScreen{width: 4, height: 80, done: make(chan struct{})}
	pixel := []byte{9, 8, 7, 255}
	for y := 0; y < 80; y++ {
		rgba := make([]byte, 4*4)
		for i := 0; i < 4; i++ {
			copy(rgba[i*4:], pixel)
		}
		screen.emit(Bitmap{X: 0, Y: y, Width: 4, Height: 1, RGBA: rgba})
	}
	var got []Bitmap
	screen.OnUpdate(func(b Bitmap) { got = append(got, b) })
	if len(got) != 1 {
		t.Fatalf("replayed %d updates, want the whole screen once", len(got))
	}
	if got[0].Y != 0 || got[0].Height != 80 || got[0].Width != 4 {
		t.Fatalf("replayed %+v", got[0])
	}
	if got[0].RGBA[3] != 255 || got[0].RGBA[0] != 9 {
		t.Fatalf("top row was not kept: %v", got[0].RGBA[:4])
	}
	last := (79*4 + 0) * 4
	if got[0].RGBA[last+3] != 255 {
		t.Fatal("bottom row was not kept")
	}
}
