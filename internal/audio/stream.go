package audio

import (
	"context"
	"fmt"
	"io"
)

type Route struct {
	Output string
	Mic    string
}

func (r Route) Check() error {
	if r.Mic != "" && r.Output == "" {
		return fmt.Errorf("для -mic явно укажите отдельный -output виртуального кабеля")
	}
	if r.Mic != "" && r.Output == r.Mic {
		return fmt.Errorf("одинаковые вход и выход запрещены")
	}
	return nil
}
func send(ctx context.Context, raw []byte, mic io.Reader, w io.Writer) error {
	var input, mixed [Rate * 2 / 100]byte
	for len(raw) > 0 {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		size := min(len(raw), len(input))
		block := raw[:size]
		if mic != nil {
			if _, err := io.ReadFull(mic, input[:size]); err != nil {
				return err
			}
			Mix(mixed[:size], block, input[:size])
			block = mixed[:size]
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, e := w.Write(block)
		if e != nil {
			return e
		}
		if n != size {
			return io.ErrShortWrite
		}
		raw = raw[size:]
	}
	return nil
}

type Endpoint struct {
	ID, Name string
	Input    bool
}

func forwardFrames(ctx context.Context, mic io.Reader, dst io.Writer) error {
	var block [Rate * 2 / 100]byte
	for ctx.Err() == nil {
		if _, e := io.ReadFull(mic, block[:]); e != nil {
			return e
		}
		if e := ctx.Err(); e != nil {
			return e
		}
		n, e := dst.Write(block[:])
		if e != nil {
			return e
		}
		if n != len(block) {
			return io.ErrShortWrite
		}
	}
	return ctx.Err()
}
