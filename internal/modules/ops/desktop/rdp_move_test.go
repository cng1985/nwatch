package desktop

import (
	"image"
	"testing"

	"github.com/tomatome/grdp/protocol/pdu"
)

func TestMoveScreenRectKeepsPixels(t *testing.T) {
	screen := &rdpScreen{width: 8, height: 4, fb: image.NewRGBA(image.Rect(0, 0, 8, 4))}
	pix := make([]byte, 2*2*4)
	for i := 0; i < 4; i++ {
		pix[i*4+0] = byte(10 + i)
		pix[i*4+3] = 255
	}
	screen.remember(Bitmap{X: 1, Y: 1, Width: 2, Height: 2, RGBA: pix})

	moved, ok := screen.moveLocked(&pdu.Scrblt{X: 4, Y: 0, Cx: 2, Cy: 2, Opcode: 0xCC, Srcx: 1, Srcy: 1}, pdu.OrderPdu{})
	if !ok || moved.X != 4 || moved.Y != 0 || moved.Width != 2 || moved.Height != 2 {
		t.Fatalf("moved %+v ok=%v", moved, ok)
	}
	if moved.RGBA[0] != 10 || moved.RGBA[4] != 11 || moved.RGBA[8] != 12 || moved.RGBA[12] != 13 {
		t.Fatalf("pixels %v", moved.RGBA)
	}
	if screen.fb.RGBAAt(4, 0).R != 10 || screen.fb.RGBAAt(5, 1).R != 13 {
		t.Fatalf("framebuffer was not updated")
	}
}

func TestMoveScreenRectClipsToFramebuffer(t *testing.T) {
	screen := &rdpScreen{width: 4, height: 2, fb: image.NewRGBA(image.Rect(0, 0, 4, 2))}
	screen.remember(Bitmap{X: 0, Y: 0, Width: 2, Height: 1, RGBA: []byte{9, 0, 0, 255, 8, 0, 0, 255}})
	moved, ok := screen.moveLocked(&pdu.Scrblt{X: 3, Y: 0, Cx: 3, Cy: 1, Opcode: 0xCC, Srcx: 0, Srcy: 0}, pdu.OrderPdu{})
	if !ok || moved.X != 3 || moved.Width != 1 || moved.Height != 1 || moved.RGBA[0] != 9 {
		t.Fatalf("moved %+v %v", moved, moved.RGBA)
	}
}
