package desktop

import (
	"image"
	"testing"
)

func TestTakeDirtyMergesAdjacentTiles(t *testing.T) {
	s := &live{
		fb:   image.NewRGBA(image.Rect(0, 0, 192, 128)),
		wake: make(chan struct{}, 1),
	}
	for _, y := range []int{0, 64} {
		for _, x := range []int{0, 64, 128} {
			px := make([]byte, 64*64*4)
			px[0], px[1], px[2], px[3] = byte(x), byte(y), 7, 255
			s.paint(Bitmap{X: x, Y: y, Width: 64, Height: 64, RGBA: px})
		}
	}
	got := s.takeDirty()
	if len(got) != 1 || got[0].X != 0 || got[0].Y != 0 || got[0].Width != 192 || got[0].Height != 128 {
		t.Fatalf("merged %+v", got)
	}
	if got[0].RGBA[0] != 0 || got[0].RGBA[1] != 0 || got[0].RGBA[2] != 7 {
		t.Fatalf("origin pixel %v", got[0].RGBA[:4])
	}
}

func TestCoalesceDirtyKeepsAGap(t *testing.T) {
	got := coalesceDirty([]image.Rectangle{
		image.Rect(0, 0, 64, 64),
		image.Rect(128, 0, 192, 64),
	})
	if len(got) != 2 {
		t.Fatalf("gap should stay two rects, got %v", got)
	}
}
