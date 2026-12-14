package core

import (
	"bytes"
	"encoding/hex"
	"io"
	"testing"
)

func TestWriteUInt16LE(t *testing.T) {
	buff := &bytes.Buffer{}
	WriteUInt32LE(66538, buff)
	result := hex.EncodeToString(buff.Bytes())
	expected := "ea030100"
	if result != expected {
		t.Error(result, "not equals to", expected)
	}
}

func TestReadUInt8EmptyDoesNotPanic(t *testing.T) {
	n, err := ReadUInt8(bytes.NewReader(nil))
	if err == nil || n != 0 {
		t.Fatalf("empty read %d %v", n, err)
	}
	if err != io.EOF && err != io.ErrUnexpectedEOF {
		t.Fatalf("err %v", err)
	}
}
