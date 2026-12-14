package pdu

import (
	"bytes"
	"testing"
)

func TestCacheBitmapV2UsesVariableIntegers(t *testing.T) {
	// 宽高 64 都小于 128，各 1 字节。长度 23 小于 64，也是 1 字节。
	// 按 uint16 去读会得到 0x0417，并把索引当成位图的第一个字节。
	shortData := bytes.Repeat([]byte{0x11}, 23)
	shortBody := []byte{0x40, 0x40, 0x17, 0x04}
	shortBody = append(shortBody, shortData...)
	parseCacheV2(t, 0x0421, true, shortBody)
	assertCached(t, 1, 4, 64, 64, 16, true, shortData)

	// 0x40 0x17 这种两字节长度值是 23。当成小端 uint16 会读成 5952。
	encoded := []byte{0x40, 0x40, 0x40, 0x17, 0x05}
	encoded = append(encoded, bytes.Repeat([]byte{0x22}, 23)...)
	parseCacheV2(t, 0x0421, true, encoded)
	assertCached(t, 1, 5, 64, 64, 16, true, bytes.Repeat([]byte{0x22}, 23))

	// 宽 128、长度 200、索引 200 都要第二个字节。
	wide := []byte{0x80, 0x80, 0x40, 0x40, 0xC8, 0x80, 0xC8}
	wideData := bytes.Repeat([]byte{0x33}, 200)
	wide = append(wide, wideData...)
	parseCacheV2(t, 0x0421, true, wide)
	assertCached(t, 1, 200, 128, 64, 16, true, wideData)
}

func TestCacheBitmapV2DoNotCacheUsesWaitingIndex(t *testing.T) {
	body := []byte{0x40, 0x40, 0x17, 0x01}
	body = append(body, bytes.Repeat([]byte{0x44}, 23)...)
	// CBR2_DO_NOT_CACHE 在标志的高位，解析后索引固定是 32767。
	parseCacheV2(t, 0x0421|0x0800, true, body)
	assertCached(t, 1, 0x7FFF, 64, 64, 16, true, bytes.Repeat([]byte{0x44}, 23))
}

func parseCacheV2(t *testing.T, flags uint16, compressed bool, body []byte) {
	t.Helper()
	var sec Secondary
	sec.updateCacheBitmapV2Order(bytes.NewReader(body), compressed, flags)
}

func assertCached(t *testing.T, id, idx uint16, w, h, bpp int, compressed bool, data []byte) {
	t.Helper()
	gotW, gotH, gotBpp, gotCompressed, stream, ok := CachedBitmap(id, idx)
	if !ok || gotW != w || gotH != h || gotBpp != bpp || gotCompressed != compressed || !bytes.Equal(stream, data) {
		t.Fatalf("cache %d:%d got %d %d bpp %d compressed %v n %d ok %v", id, idx, gotW, gotH, gotBpp, gotCompressed, len(stream), ok)
	}
}
