package pdu

import (
	"bytes"
	"testing"
)

func TestReadFastPathLength(t *testing.T) {
	n, err := readFastPathLength(bytes.NewReader([]byte{0x9A, 0x03, 0x00}))
	if err != nil || n != 0x039A {
		t.Fatalf("length %d %v", n, err)
	}
}
