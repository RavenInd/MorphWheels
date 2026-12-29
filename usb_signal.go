package main

import (
	"encoding/binary"
	"math"

	"example.com/gachiduo/internal/audio"
)

// Each pass uses a different bundled wheel clip and a distinct pair of
// 100 ms sweeps. A late copy of an earlier request cannot satisfy a new one.
const usbStamp = audio.Rate / 10

var usbClips = [...]string{"01_Lane", "04_Vision", "03_Stacks"}

func usbPhrase(pass int) ([]byte, error) {
	wav, err := builtins.ReadFile("packs/black/audio/G65_Black_" + usbClips[pass] + ".wav")
	if err != nil {
		return nil, err
	}
	voice, err := audio.Decode(wav, ".wav")
	if err != nil {
		return nil, err
	}
	p := make([]byte, len(voice)+4*usbStamp)
	copy(p[2*usbStamp:], gain(voice, 60))
	for i := 0; i < usbStamp; i++ {
		t := float64(i) / audio.Rate
		f := float64(470 + pass*480)
		env := min(1., t*120, (.1-t)*120)
		for _, end := range []bool{false, true} {
			pos, start, slope := 2*i, f, 3600.
			if end {
				pos += len(p) - 2*usbStamp
				start += 360
				slope = -slope
			}
			v := int16(5900 * env * math.Sin(2*math.Pi*t*(start+.5*slope*t)))
			binary.LittleEndian.PutUint16(p[pos:], uint16(v))
		}
	}
	return p, nil
}

type usbHit struct{ pos, score int }
type usbMatch struct {
	Head, Voice, Tail    usbHit
	Drift, Heard, Active int
}

func (m usbMatch) ok() bool {
	return m.Head.score >= 550 && m.Voice.score >= 500 && m.Tail.score >= 550 && m.Drift >= -480 && m.Drift <= 480 && m.Active > 0 && 5*m.Heard >= 4*m.Active
}

// Signed mono PCM16 at 48 kHz. Coarse search at 8 kHz, then refine within
// a few samples. Normalization tolerates input gain changes and polarity.
func usbFind(raw, ref []byte, lo, hi int) usbHit {
	best := usbHit{pos: -1}
	lo = max(lo, 0)
	hi = min(hi, (len(raw)-len(ref))/2)
	if len(ref) == 0 || len(ref) > len(raw) || hi < lo {
		return best
	}
	var energy float64
	for i := 0; i+1 < len(ref); i += 12 {
		v := float64(int16(binary.LittleEndian.Uint16(ref[i:])))
		energy += v * v
	}
	if energy == 0 {
		return best
	}
	at := func(pos int) {
		var dot, power float64
		src := raw[2*pos:]
		for i := 0; i+1 < len(ref); i += 12 {
			x := float64(int16(binary.LittleEndian.Uint16(src[i:])))
			y := float64(int16(binary.LittleEndian.Uint16(ref[i:])))
			dot += x * y
			power += x * x
		}
		if power > 0 {
			score := int(math.Round(1000 * math.Abs(dot) / math.Sqrt(energy*power)))
			if score > best.score {
				best = usbHit{pos, score}
			}
		}
	}
	for i := lo; i <= hi; i += 6 {
		at(i)
	}
	center := best.pos
	for i := max(lo, center-6); i <= min(hi, center+6); i++ {
		at(i)
	}
	return best
}
func matchUSB(raw, packet []byte) usbMatch {
	n := len(packet) / 2
	if n <= 2*usbStamp {
		return usbMatch{}
	}
	head := usbFind(raw, packet[:2*usbStamp], 0, len(raw)/2)
	if head.pos < 0 {
		return usbMatch{Head: head}
	}
	start, end := head.pos+usbStamp, head.pos+n-usbStamp
	voice := usbFind(raw, packet[2*usbStamp:len(packet)-2*usbStamp], start-48, start+48)
	tail := usbFind(raw, packet[len(packet)-2*usbStamp:], end-2400, end+2400)
	m := usbMatch{Head: head, Voice: voice, Tail: tail, Drift: tail.pos - end}
	// A loud fragment alone can correlate well with the whole reference.
	// Check audible 100 ms sections independently; skip reference silence.
	if voice.pos >= 0 {
		for j := start; j+usbStamp <= end; j += usbStamp {
			off := j - head.pos
			part := packet[2*off : 2*(off+usbStamp)]
			var energy int64
			for k := 0; k < len(part); k += 2 {
				x := int64(int16(binary.LittleEndian.Uint16(part[k:])))
				energy += x * x
			}
			if energy < usbStamp*220*220 {
				continue
			}
			m.Active++
			at := voice.pos + j - start
			if usbFind(raw, part, at-6, at+6).score >= 400 {
				m.Heard++
			}
		}
	}
	return m
}
