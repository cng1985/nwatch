package desktop

import (
	"encoding/binary"
	"errors"
)

// 静态虚拟通道把一条消息切成最多 1600 字节的小段，每段前面是总长度和首尾标记。
const (
	chanChunk        = 1600
	chanFlagFirst    = 0x00000001
	chanFlagLast     = 0x00000002
	chanFlagShow     = 0x00000010
	chanMaxMessage   = 16 << 20
	chanOptionInit   = 0x80000000
	chanOptionEncRDP = 0x40000000
	chanOptionShow   = 0x00200000
)

var errChanFrame = errors.New("虚拟通道数据不完整")

// chanFrames 把一条消息切成可以直接发到通道上的小段。
func chanFrames(msg []byte) [][]byte {
	total := len(msg)
	count := (total + chanChunk - 1) / chanChunk
	if count == 0 {
		count = 1
	}
	out := make([][]byte, 0, count)
	for off := 0; off == 0 || off < total; off += chanChunk {
		end := off + chanChunk
		if end > total {
			end = total
		}
		flags := uint32(chanFlagShow)
		if off == 0 {
			flags |= chanFlagFirst
		}
		if end == total {
			flags |= chanFlagLast
		}
		frame := make([]byte, 8+end-off)
		binary.LittleEndian.PutUint32(frame[0:], uint32(total))
		binary.LittleEndian.PutUint32(frame[4:], flags)
		copy(frame[8:], msg[off:end])
		out = append(out, frame)
		if end == total {
			break
		}
	}
	return out
}

// chanAssembler 把收到的小段拼回一条完整的消息。
type chanAssembler struct {
	buf   []byte
	total int
	open  bool
}

func (a *chanAssembler) add(frame []byte) ([]byte, bool, error) {
	if len(frame) < 8 {
		return nil, false, errChanFrame
	}
	total := int(binary.LittleEndian.Uint32(frame[0:]))
	flags := binary.LittleEndian.Uint32(frame[4:])
	data := frame[8:]
	if flags&chanFlagFirst != 0 {
		if total < 0 || total > chanMaxMessage {
			a.open = false
			a.buf = nil
			return nil, false, errChanFrame
		}
		a.open = true
		a.total = total
		// 总长度是对方说的，先只留一小块，收到多少再长多少。
		reserve := total
		if reserve > 1<<20 {
			reserve = 1 << 20
		}
		a.buf = make([]byte, 0, reserve)
	}
	if !a.open {
		return nil, false, errChanFrame
	}
	if len(a.buf)+len(data) > a.total {
		a.open = false
		a.buf = nil
		return nil, false, errChanFrame
	}
	a.buf = append(a.buf, data...)
	if flags&chanFlagLast == 0 {
		return nil, false, nil
	}
	msg := a.buf
	a.open = false
	a.buf = nil
	return msg, true, nil
}
