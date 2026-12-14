package pdu

import "testing"

func TestBoundsRectIsInclusive(t *testing.T) {
	order := &OrderPdu{
		ControlFlags: TS_BOUNDS,
		Primary:      &Primary{Bounds: Bounds{left: 1, top: 2, right: 5, bottom: 8}},
	}
	left, top, right, bottom, ok := order.BoundsRect()
	if !ok || left != 1 || top != 2 || right != 5 || bottom != 8 {
		t.Fatalf("bounds %d %d %d %d %v", left, top, right, bottom, ok)
	}
	if _, _, _, _, ok := (&OrderPdu{}).BoundsRect(); ok {
		t.Fatal("missing bounds reported present")
	}
}
