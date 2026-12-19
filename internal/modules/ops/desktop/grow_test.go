package desktop

import (
	"image"
	"testing"
)

func TestPaintGrowsWhenTheTaskbarIsBelowTheRequestedSize(t *testing.T) {
	item := &live{width: 4, height: 4, fb: image.NewRGBA(image.Rect(0, 0, 4, 4)), wake: make(chan struct{}, 1)}
	rgba := make([]byte, 4*2*4)
	for i := 0; i < len(rgba); i += 4 {
		rgba[i], rgba[i+1], rgba[i+2], rgba[i+3] = 1, 2, 3, 255
	}
	item.paint(Bitmap{X: 0, Y: 4, Width: 4, Height: 2, RGBA: rgba})
	w, h := item.Size()
	if w != 4 || h != 6 {
		t.Fatalf("size %d×%d, want 4×6", w, h)
	}
	if item.fb.Pix[item.fb.PixOffset(0, 5)+3] != 255 {
		t.Fatal("bottom row was dropped")
	}
}
