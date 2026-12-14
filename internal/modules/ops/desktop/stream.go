package desktop

import "encoding/binary"

// encodeBitmap 把一块画面打成浏览器能直接贴上的二进制帧：
// 小端 uint16 的 x、y、宽、高，后面是自上而下的 RGBA。
func encodeBitmap(b Bitmap) ([]byte, bool) {
	if b.Width <= 0 || b.Height <= 0 || b.Width > 4096 || b.Height > 4096 {
		return nil, false
	}
	if b.X < 0 || b.Y < 0 || b.X > 65535 || b.Y > 65535 {
		return nil, false
	}
	n := b.Width * b.Height * 4
	if len(b.RGBA) < n {
		return nil, false
	}
	buf := make([]byte, 8+n)
	binary.LittleEndian.PutUint16(buf[0:], uint16(b.X))
	binary.LittleEndian.PutUint16(buf[2:], uint16(b.Y))
	binary.LittleEndian.PutUint16(buf[4:], uint16(b.Width))
	binary.LittleEndian.PutUint16(buf[6:], uint16(b.Height))
	copy(buf[8:], b.RGBA[:n])
	return buf, true
}
