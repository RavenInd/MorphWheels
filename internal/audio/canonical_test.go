package audio

import "testing"

func TestCanonicalWave(t *testing.T) {
	for _, n := range []int{2, 48000, 960000} {
		b := Wave(make([]byte, n))
		if !CanonicalWave(b) {
			t.Fatal(n)
		}
		for i := 0; i < 44; i++ {
			b[i] ^= 1
			if CanonicalWave(b) {
				t.Fatal("invalid header", i)
			}
			b[i] ^= 1
		}
		if CanonicalWave(b[:len(b)-2]) {
			t.Fatal("short payload")
		}
	}
	for _, n := range []int{0, 1, 959999, 960002} {
		if CanonicalWave(Wave(make([]byte, n))) {
			t.Fatal("invalid length", n)
		}
	}
}
