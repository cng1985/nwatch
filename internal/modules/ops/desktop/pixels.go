package desktop

// 普通位图和未压缩的缓存位图按自底向上解开。压缩过的缓存位图解开后已经是自上而下，
// 再翻一次会让每一块上下颠倒，画面就出现一条条横纹。16 位是 RGB565。

func bytesPerPixel(bits uint16) int {
	switch bits {
	case 8:
		return 1
	case 15, 16:
		return 2
	case 24:
		return 3
	case 32:
		return 4
	default:
		return 0
	}
}

func rgbaFromRDP(data []byte, width, height, bpp int) []byte {
	return rgbaOriented(data, width, height, bpp, true)
}

// rgbaFromTopDown 用于已经按自上而下解开的缓存位图。再翻一次会把每块画面上下颠倒。
func rgbaFromTopDown(data []byte, width, height, bpp int) []byte {
	return rgbaOriented(data, width, height, bpp, false)
}

func rgbaOriented(data []byte, width, height, bpp int, bottomUp bool) []byte {
	if width <= 0 || height <= 0 || bpp <= 0 || bpp > 4 {
		return nil
	}
	tight := width * bpp
	padded := tight
	if rem := padded % 4; rem != 0 {
		padded += 4 - rem
	}
	stride := tight
	switch {
	case padded != tight && len(data) >= padded*height:
		stride = padded
	case len(data) >= tight*height:
		stride = tight
	default:
		return nil
	}
	out := make([]byte, width*height*4)
	for y := 0; y < height; y++ {
		srcY := y
		if bottomUp {
			srcY = height - 1 - y
		}
		row := data[srcY*stride : srcY*stride+tight]
		for x := 0; x < width; x++ {
			r, g, b, a := pixelRGBA(row[x*bpp : x*bpp+bpp])
			i := (y*width + x) * 4
			out[i], out[i+1], out[i+2], out[i+3] = r, g, b, a
		}
	}
	return out
}

func pixelRGBA(p []byte) (byte, byte, byte, byte) {
	switch len(p) {
	case 1:
		return p[0], p[0], p[0], 255
	case 2:
		v := uint16(p[0]) | uint16(p[1])<<8
		r := int((v >> 11) & 0x1f)
		g := int((v >> 5) & 0x3f)
		b := int(v & 0x1f)
		return byte(r * 255 / 31), byte(g * 255 / 63), byte(b * 255 / 31), 255
	case 3:
		return p[0], p[1], p[2], 255
	default:
		a := p[3]
		if a == 0 {
			a = 255
		}
		return p[0], p[1], p[2], a
	}
}
