package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

func TestStreaming(t *testing.T) {
	a := bytes.Repeat([]byte{0x20, 0x10}, 2023)
	b := bytes.Repeat([]byte{0x40, 0x10}, 2023)
	ctx := context.Background()
	var out bytes.Buffer
	if e := send(ctx, a, bytes.NewReader(b), &out); e != nil || !bytes.Equal(out.Bytes(), bytes.Repeat([]byte{0x30, 0x10}, 2023)) {
		t.Fatal(e)
	}
	out.Reset()
	if e := send(ctx, a, nil, &out); e != nil || !bytes.Equal(a, out.Bytes()) {
		t.Fatal(e)
	}
	ctx2, cancel := context.WithCancel(ctx)
	cancel()
	out.Reset()
	if e := send(ctx2, a, nil, &out); !errors.Is(e, context.Canceled) || out.Len() != 0 {
		t.Fatal("cancel")
	}
	if e := send(ctx, a, bytes.NewReader(b[:8]), &out); !errors.Is(e, io.ErrUnexpectedEOF) {
		t.Fatal(e)
	}
	if (Route{Mic: "x"}).Check() == nil || (Route{Output: "x", Mic: "x"}).Check() == nil {
		t.Fatal("route")
	}
}
func TestPadding(t *testing.T) {
	b := make([]byte, 100)
	b[1] = 0xfb
	b[3] = 0xc0
	copy(b[21:], "Info")
	binary.BigEndian.PutUint32(b[25:], 1)
	binary.BigEndian.PutUint32(b[29:], 418)
	copy(b[33:], "Lavc")
	copy(b[54:], []byte{0x24, 3, 0xc0})
	raw := make([]byte, 419*1152*4)
	if len(gapless(b, raw)) != 480000*4 {
		t.Fatal("gapless")
	}
	if len(gapless(b, raw[:len(raw)-4])) != len(raw)-4 {
		t.Fatal("count mismatch")
	}
	if _, e := audioFrames([]byte("ID3\x03\x00\x00\x7f\x7f\x7f\x7f")); e == nil {
		t.Fatal("invalid id3")
	}
}

type cancelInput struct{ stop context.CancelFunc }

func (c cancelInput) Read(b []byte) (int, error) { c.stop(); return len(b), nil }
func TestDropMicOnRelease(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var out bytes.Buffer
	if err := forwardFrames(ctx, cancelInput{cancel}, &out); !errors.Is(err, context.Canceled) || out.Len() != 0 {
		t.Fatal("frame forwarded after release")
	}
	sample := bytes.Repeat([]byte{13}, Rate*2/100)
	if err := forwardFrames(t.Context(), bytes.NewReader(sample), &out); !errors.Is(err, io.EOF) || !bytes.Equal(out.Bytes(), sample) {
		t.Fatal("physical mic data")
	}
}
