package audio

import (
	"bytes"
	"testing"
)

func TestLimits(t *testing.T) {
	for _, n := range []int{0, 1, 480000, 480001} {
		b := make([]byte, n*2)
		pcm, e := Decode(Wave(b), ".wav")
		if (e == nil) != (n > 0 && n <= 480000) || e == nil && !bytes.Equal(pcm, b) {
			t.Errorf("%d: %v", n, e)
		}
	}
	for _, ext := range []string{".wav", ".mp3", ".ogg"} {
		if _, err := Decode([]byte("garbage"), ext); err == nil {
			t.Error(ext)
		}
	}
}
func TestMix(t *testing.T) {
	a := []byte{0xff, 0x7f, 0, 0x80, 4, 0}
	b := a[:4]
	o := make([]byte, 6)
	Mix(o, a, b)
	if !bytes.Equal(o, []byte{255, 127, 0, 128, 2, 0}) {
		t.Error(o)
	}
}
func TestStereo(t *testing.T) {
	b := Wave([]byte{10, 0, 20, 0, 20, 0, 40, 0})
	le.PutUint16(b[22:], 2)
	le.PutUint32(b[24:], 24000)
	le.PutUint16(b[32:], 4)
	got, e := Decode(b, ".wav")
	if e != nil || !bytes.Equal(got, []byte{15, 0, 23, 0, 30, 0, 30, 0}) {
		t.Fatal(got, e)
	}
}
