package pdu

import (
	"bytes"
	"testing"
)

func TestReadFastPathLength(t *testing.T) {
	n, err := readFastPathLength(bytes.NewReader([]byte{0x20, 0x99}))
	if err != nil || n != 0x20 {
		t.Fatalf("short %d %v", n, err)
	}
	n, err = readFastPathLength(bytes.NewReader([]byte{0x81, 0x2C}))
	if err != nil || n != 300 {
		t.Fatalf("long %d %v", n, err)
	}
}
