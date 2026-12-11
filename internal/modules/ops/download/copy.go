package download

import (
	"context"
	"errors"
	"io"
	"time"
)

const stallAfter = 90 * time.Second

// copyProgress 把 src 写入 dst。取消或超过 90 秒没有新数据时关闭 src 并返回。
func copyProgress(ctx context.Context, dst io.Writer, src io.ReadCloser, start, max int64, onBytes func(done int64)) (int64, error) {
	defer src.Close()
	buf := make([]byte, 32*1024)
	done := start
	for {
		type readResult struct {
			n   int
			err error
		}
		ch := make(chan readResult, 1)
		go func() {
			n, err := src.Read(buf)
			ch <- readResult{n, err}
		}()
		timer := time.NewTimer(stallAfter)
		var res readResult
		select {
		case <-ctx.Done():
			timer.Stop()
			src.Close()
			return done, ctx.Err()
		case <-timer.C:
			src.Close()
			return done, errStall
		case res = <-ch:
			timer.Stop()
		}
		if res.n > 0 {
			written, err := dst.Write(buf[:res.n])
			done += int64(written)
			if onBytes != nil {
				onBytes(done)
			}
			if err != nil {
				return done, err
			}
			if max > 0 && done > max {
				return done, errTooLarge
			}
		}
		if res.err != nil {
			if errors.Is(res.err, io.EOF) {
				return done, nil
			}
			return done, res.err
		}
	}
}
