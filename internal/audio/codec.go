// Package audio normalizes input clips to signed mono PCM16 little endian at 48 kHz.
package audio

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"github.com/hajimehoshi/go-mp3"
	"io"
	"math"
)

const Rate = 48000
const MaxFile = 16 << 20

var le = binary.LittleEndian

type Clip struct {
	Name string
	PCM  []byte
}

func (c Clip) Seconds() float64 { return float64(len(c.PCM)) / (Rate * 2) }

func wav(b []byte) (raw []byte, channels, rate int, err error) {
	bad := fmt.Errorf("ожидается WAV PCM16, моно или стерео")
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" || int(le.Uint32(b[4:8]))+8 != len(b) {
		return nil, 0, 0, bad
	}
	for b = b[12:]; len(b) > 0; {
		if len(b) < 8 {
			return nil, 0, 0, bad
		}
		sz := int(le.Uint32(b[4:]))
		end := 8 + sz
		if end+sz%2 > len(b) {
			return nil, 0, 0, bad
		}
		block := b[8:end]
		switch string(b[:4]) {
		case "fmt ":
			if len(block) < 16 || channels != 0 || le.Uint16(block) != 1 || le.Uint16(block[14:]) != 16 {
				return nil, 0, 0, bad
			}
			channels = int(le.Uint16(block[2:]))
			rate = int(le.Uint32(block[4:]))
			if channels < 1 || channels > 2 || int(le.Uint16(block[12:])) != 2*channels {
				return nil, 0, 0, bad
			}
		case "data":
			if raw != nil {
				return nil, 0, 0, bad
			}
			raw = block
		}
		b = b[end+sz%2:]
	}
	return
}

func Decode(b []byte, ext string) (pcm []byte, err error) {
	if len(b) == 0 || len(b) > MaxFile {
		return nil, fmt.Errorf("размер вне диапазона 1 Б – 16 МиБ")
	}
	var raw []byte
	var rate, channels int
	switch ext {
	case ".wav":
		raw, channels, rate, err = wav(b)
	case ".mp3":
		// Stream without seeking to bound decoder work for long files.
		defer func() {
			if recover() != nil {
				pcm = nil
				err = fmt.Errorf("повреждённый MP3")
			}
		}()
		b, err = audioFrames(b)
		if err != nil {
			return nil, err
		}
		d, e := mp3.NewDecoder(struct{ io.Reader }{bytes.NewReader(b)})
		if e != nil {
			return nil, e
		}
		rate = d.SampleRate()
		channels = 2
		raw, err = io.ReadAll(io.LimitReader(d, int64(rate*4*10+4*10000)))
		raw = gapless(b, raw)
	default:
		return nil, fmt.Errorf("неизвестный формат %q", ext)
	}
	if err != nil {
		return nil, err
	}
	if channels < 1 || rate < 8000 || rate > 192000 || len(raw) == 0 || len(raw)%(2*channels) != 0 {
		return nil, fmt.Errorf("некорректный поток PCM")
	}
	n := len(raw) / (2 * channels)
	if n > rate*10 {
		return nil, fmt.Errorf("дольше 10 с после декодирования")
	}
	if rate == Rate && channels == 1 {
		return bytes.Clone(raw), nil
	}
	sample := func(i int) float64 {
		frame := raw[i*channels*2:]
		v := float64(int16(le.Uint16(frame)))
		if channels == 2 {
			v = (v + float64(int16(le.Uint16(frame[2:])))) / 2
		}
		return v
	}
	size := (n*Rate + rate - 1) / rate
	pcm = make([]byte, 2*size)
	for i := 0; i < size; i++ {
		x := float64(i*rate) / Rate
		j := int(x)
		t := x - float64(j)
		v := sample(j)*(1-t) + sample(min(j+1, n-1))*t
		le.PutUint16(pcm[i*2:], uint16(int16(math.Round(v))))
	}
	return pcm, nil
}

// Equal headroom for two full-scale sources, no wrap on negative peaks.
func Mix(dst, a, b []byte) {
	for i := 0; i+1 < len(dst); i += 2 {
		var v int32
		if i+1 < len(a) {
			v += int32(int16(le.Uint16(a[i:])))
		}
		if i+1 < len(b) {
			v += int32(int16(le.Uint16(b[i:])))
		}
		le.PutUint16(dst[i:], uint16(int16(v/2)))
	}
}
func Wave(samples []byte) []byte {
	b := make([]byte, 44+len(samples))
	waveHeader(b, len(samples))
	copy(b[44:], samples)
	return b
}

// In a normalized PCM16 file every sample value is valid. Verify every
// byte of the header without allocating or resampling the payload.
func CanonicalWave(b []byte) bool {
	if len(b) <= 44 || len(b) > 44+Rate*20 || len(b)%2 != 0 {
		return false
	}
	var want [44]byte
	waveHeader(want[:], len(b)-44)
	return bytes.Equal(want[:], b[:44])
}
func waveHeader(b []byte, n int) {
	copy(b, "RIFF")
	le.PutUint32(b[4:], uint32(n+36))
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], 1)
	le.PutUint32(b[24:], Rate)
	le.PutUint32(b[28:], Rate*2)
	le.PutUint16(b[32:], 2)
	le.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(n))
}

// Skip ID3v2 only after checking the encoded length against the input buffer.
func audioFrames(b []byte) ([]byte, error) {
	for len(b) >= 3 && string(b[:3]) == "ID3" {
		if len(b) < 10 {
			return nil, fmt.Errorf("short ID3 header")
		}
		n := 0
		for _, c := range b[6:10] {
			if c >= 128 {
				return nil, fmt.Errorf("invalid ID3 size")
			}
			n = n*128 + int(c)
		}
		if b[3] == 4 && b[5]&16 != 0 {
			n += 10
		}
		if n > len(b)-10 {
			return nil, fmt.Errorf("truncated ID3")
		}
		b = b[n+10:]
	}
	if len(b) < 4 || b[0] != 0xff || b[1]&0xe6 != 0xe2 {
		return nil, fmt.Errorf("нет MPEG Layer III")
	}
	return b, nil
}

// go-mp3 includes the silent Xing frame. Respect gapless LAME-style metadata
// only when the declared frame count agrees exactly with the decoded length.
func gapless(b, pcm []byte) []byte {
	if len(b) < 4 {
		return pcm
	}
	mono := b[3]>>6 == 3
	samples, offset := 1152, 36
	if mono {
		offset = 21
	}
	if (b[1]>>3)&3 != 3 {
		samples = 576
		offset = 21
		if mono {
			offset = 13
		}
	}
	if b[1]&1 == 0 {
		offset += 2
	}
	if len(b) < offset+12 {
		return pcm
	}
	if tag := string(b[offset : offset+4]); tag != "Xing" && tag != "Info" {
		return pcm
	}
	flags := binary.BigEndian.Uint32(b[offset+4:])
	if flags&1 == 0 || flags > 15 {
		return pcm
	}
	frames := int(binary.BigEndian.Uint32(b[offset+8:]))
	if frames == 0 || (frames+1)*samples*4 != len(pcm) {
		return pcm
	}
	offset += 12
	if flags&2 != 0 {
		offset += 4
	}
	if flags&4 != 0 {
		offset += 100
	}
	if flags&8 != 0 {
		offset += 4
	}
	pcm = pcm[4*samples:]
	if len(b) < offset+24 {
		return pcm
	}
	switch string(b[offset : offset+4]) {
	case "LAME", "Lavc", "Lavf":
	default:
		return pcm
	}
	pad := b[offset+21 : offset+24]
	delay := int(pad[0])*16 + int(pad[1]>>4)
	end := int(pad[1]&15)*256 + int(pad[2])
	if end < 529 || delay+end >= len(pcm)/4 {
		return pcm
	}
	return pcm[4*(delay+529) : len(pcm)-4*(end-529)]
}
