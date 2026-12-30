// Package render is the shared software renderer for the native surfaces.
package render

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"sync"
	"unicode/utf8"

	"example.com/gachiduo/internal/wheel"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const Size = 640
const Width = 736
const Height = 760
const CenterY = 360

var paper = color.RGBA{250, 244, 249, 255}
var slate = color.RGBA{193, 186, 201, 255}
var ink = color.RGBA{26, 24, 29, 255}
var accents = []color.RGBA{{}, {255, 153, 163, 255}, {255, 136, 183, 255}, {245, 123, 212, 255}}
var regular, _ = opentype.Parse(goregular.TTF)
var bold, _ = opentype.Parse(gobold.TTF)

// Cached OpenType faces reuse a mutable glyph mask. Hold facesMu over
// measurement and drawing, including the use of masks returned by Glyph.
var facesMu sync.Mutex
var faces = map[int]font.Face{}

func face(size int) font.Face {
	if f := faces[size]; f != nil {
		return f
	}
	t := regular
	k := size
	if k < 0 {
		t = bold
		k = -k
	}
	f, e := opentype.NewFace(t, &opentype.FaceOptions{Size: float64(k), DPI: 72, Hinting: font.HintingFull})
	if e != nil {
		panic(e)
	}
	faces[size] = f
	return f
}

// Scan only the visible prefix. Long messages should not delay the
// first frame or a change of selection.
func prefix(s string, f font.Face, width int) int {
	var advance fixed.Int26_6
	var prev rune
	for at, ch := range s {
		if at != 0 {
			advance += f.Kern(prev, ch)
		}
		delta, _ := f.GlyphAdvance(ch)
		advance += delta
		if advance.Ceil() > width {
			return at
		}
		prev = ch
	}
	return len(s)
}
func fit(s string, f font.Face, width int) string {
	end := prefix(s, f, width)
	if end == len(s) {
		return s
	}
	tail := font.MeasureString(f, "…").Ceil()
	if width < tail {
		return ""
	}
	end = prefix(s[:end], f, width-tail)
	return strings.TrimSpace(s[:end]) + "…"
}
func text(m *image.RGBA, x, y, w, size int, s string, c color.RGBA) {
	facesMu.Lock()
	defer facesMu.Unlock()
	f := face(size)
	s = fit(s, f, w)
	d := font.Drawer{Dst: m, Src: image.NewUniform(c), Face: f, Dot: fixed.P(x-font.MeasureString(f, s).Round()/2, y)}
	d.DrawString(s)
}
func fill(m *image.RGBA, x, y, w, h int, c color.RGBA) {
	draw.Draw(m, image.Rect(x, y, x+w, y+h), image.NewUniform(c), image.Point{}, draw.Src)
}
func (d *Dial) channel() string {
	k := d.Key
	if d.English {
		return []string{"", "ALL CHAT", "TEAM CHAT", "VOICE"}[k]
	}
	return []string{"", "ОБЩИЙ ЧАТ", "СОЮЗНИКИ", "ГОЛОС"}[k]
}
func rgb(v int) color.RGBA { return color.RGBA{byte(v >> 16), byte(v >> 8), byte(v), 255} }
func wrap(s string, w, lines, size int) []string {
	facesMu.Lock()
	defer facesMu.Unlock()
	f := face(size)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > 240 {
		s = string([]rune(s)[:239]) + "…"
	}
	var result []string
	for s != "" && len(result) < lines {
		if len(result) == lines-1 || font.MeasureString(f, s).Ceil() <= w {
			result = append(result, fit(s, f, w))
			break
		}
		lastSpace, i := 0, 0
		for j, c := range s {
			if font.MeasureString(f, s[:j+utf8.RuneLen(c)]).Ceil() > w {
				break
			}
			if c == ' ' {
				lastSpace = j
			}
			i = j + utf8.RuneLen(c)
		}
		if lastSpace > 0 {
			i = lastSpace
		}
		if i == 0 {
			break
		}
		result = append(result, s[:i])
		s = strings.TrimSpace(s[i:])
	}
	rows := make([]row, len(result))
	for i, line := range result {
		rows[i] = row{w: w, px: -size, line: line}
	}
	balance(rows)
	for i := range result {
		result[i] = rows[i].line
	}
	return result
}

const DefaultDiameter = 576
const MinDiameter = 480
const MaxDiameter = 800
const Step = 16

type sample struct {
	offset int32
	active color.RGBA
}
type Dial struct {
	English     bool
	Hint        string
	Key         wheel.Key
	Labels      []string
	base        *image.RGBA
	spans       [11][]sample
	layout      [][]row
	preview     [][]string
	previewRows int
}

func New(k wheel.Key, labels []string) *Dial { return NewSized(k, labels, Size) }

// Both Cairo ARGB32 on little-endian Linux and UpdateLayeredWindow use
// premultiplied values. Keep the cached frame in Go's native RGBA order.
func rgba(r, g, b, a float64) color.RGBA {
	alpha := min(255, max(0, int(a+.5)))
	channel := func(c float64) uint8 { return uint8((min(255, max(0, int(c+.5)))*alpha + 127) / 255) }
	return color.RGBA{channel(r), channel(g), channel(b), uint8(alpha)}
}
func NewSized(k wheel.Key, labels []string, size int) *Dial {
	if size < MinDiameter || size > MaxDiameter {
		size = DefaultDiameter
	}
	d := &Dial{Key: k, Labels: labels, base: image.NewRGBA(image.Rect(0, 0, size, size))}
	n := len(labels)
	if n < 1 || n > 10 {
		d.Labels = nil
		return d
	}
	// Coordinates are normalized to the original 640-unit gesture model.
	// The colored edge reaches 310 units, with a 10-unit halo outside it.
	scale := float64(Size) / float64(size)
	step := 2 * math.Pi / float64(n)
	accent := accents[k]
	for y := 0; y < size; y++ {
		dy := (float64(y-size/2) + .5) * scale
		for x := 0; x < size; x++ {
			dx := (float64(x-size/2) + .5) * scale
			r := math.Sqrt(dx*dx + dy*dy)
			if r >= 320 {
				continue
			}
			if r < 131.2 {
				light := 46 - (dx+dy)*.075
				c := rgba(light, light-1, light+6, 255)
				switch {
				case r > 127:
					c = rgba(24, 20, 29, 249)
				case r > 123:
					c = rgba(95, 82, 95, 240)
				case r > 117:
					c = rgba(27, 23, 31, 255)
				default:
					t := max(0, 1-math.Abs(r-111)/13)
					c = rgba(light+72*t*t, light-1+11*t*t, light+6+43*t*t, 255)
					if math.Abs(r-111) < 1.5 {
						c = accent
					}
				}
				d.base.SetRGBA(x, y, c)
				continue
			}
			angle := math.Atan2(dx, -dy)
			section := int(math.Floor(angle/step + .5))
			idx := (section + n) % n
			gap := r * (step/2 - math.Abs(angle-float64(section)*step))
			if n == 1 {
				gap = 999
			}
			t := (dy + 310) / 620
			var c, lit color.RGBA
			switch {
			case r > 310.4:
				glow := max(0, 1-(r-310.4)/9.6)
				c = rgba(245, 62, 157, 80*glow*glow)
				lit = rgba(255, 96, 166, 215*glow*glow)
			case gap < r*math.Pi/600 || r < 134:
				c = rgba(14, 11, 19, 229)
				lit = c
			case r > 305:
				c = rgba(255-43*t, 153-85*t, 155+76*t, 252)
				lit = rgba(255, 225, 241, 255)
			default:
				light := 32 - (dy+.3*dx)/37
				rim := max(0, 1-math.Abs(r-304)/16)
				c = rgba(light+42*rim*rim, light-1, light+10+26*rim*rim, 193)
				edge := min(gap-1.2, min(305-r, r-134))
				bloom := max(0, 1-edge/26)
				bloom *= bloom
				h := (r - 134) / 171
				lit = rgba(float64(accent.R)+8*h, float64(accent.G)-33+46*h+51*bloom, float64(accent.B)-11+18*h+23*bloom, 230+22*bloom)
				if edge < 1.7 {
					lit = rgba(255, 207, 234, 255)
				}
			}
			d.base.SetRGBA(x, y, c)
			d.spans[idx+1] = append(d.spans[idx+1], sample{int32(d.base.PixOffset(x, y)), lit})
		}
	}
	for i, label := range labels {
		d.layout = append(d.layout, sectorRows(size, n, i, label, k == wheel.Sound))
		d.label(d.base, i, false)
		lines := wrap(label, int(math.Round(173/scale)), 5, -int(math.Round(16/scale)))
		d.preview = append(d.preview, lines)
		d.previewRows = max(d.previewRows, len(lines))
	}
	return d
}

type row struct {
	x, y, w, px int
	line        string
	number      bool
}

// Intersect each text line with the wedge at both its top and bottom.
// A sloping edge can make the first and last lines very different widths.
func lineBox(diameter, n, i, y, h int) (int, int) {
	size := float64(diameter)
	a := float64(i) * 2 * math.Pi / float64(n)
	ux, uy := math.Sin(a), -math.Cos(a)
	mid := int(math.Round(.348 * size * ux))
	half := math.Pi / float64(n)
	sin, cos := math.Sin(half), math.Cos(half)
	ok := func(x int) bool {
		for _, yy := range []int{y - h/2, y + h/2} {
			X, Y := float64(x), float64(yy)
			r2 := X*X + Y*Y
			if r2 < .224*.224*size*size || r2 > .464*.464*size*size {
				return false
			}
			if n > 1 && (X*ux+Y*uy)*sin-math.Abs(X*uy-Y*ux)*cos < 5 {
				return false
			}
		}
		return true
	}
	anchor := mid
	for u := 0; u < diameter/10 && !ok(anchor); u++ {
		if ok(mid + u) {
			anchor = mid + u
		} else if ok(mid - u) {
			anchor = mid - u
		}
	}
	if !ok(anchor) {
		return mid, 0
	}
	lo, hi := anchor, anchor
	for lo > mid-diameter/5 && ok(lo-1) {
		lo--
	}
	for hi < mid+diameter/5 && ok(hi+1) {
		hi++
	}
	width := min(hi-lo, diameter/4)
	return max(lo+width/2, min(mid, hi-width/2)), width
}
func nextLine(s string, f font.Face, width int, last bool) (string, string) {
	if s == "" || width < 1 {
		return "", s
	}
	if last {
		return fit(s, f, width), ""
	}
	at := prefix(s, f, width)
	if at < len(s) && s[at] != ' ' {
		if space := strings.LastIndexByte(s[:at], ' '); space > 0 && s[:space] != "♂" {
			at = space
		}
	}
	return strings.TrimSpace(s[:at]), strings.TrimSpace(s[at:])
}

// Move words toward shorter last lines while keeping the text within
// the actual chord of each row. Avoid a final line with only a symbol.
func balance(rows []row) {
	for pass := 0; pass < len(rows); pass++ {
		moved := false
		for i := len(rows) - 1; i > 0; i-- {
			prev, next := &rows[i-1], &rows[i]
			cut := strings.LastIndexByte(prev.line, ' ')
			if cut <= 0 || prev.line[:cut] == "♂" {
				continue
			}
			shifted := prev.line[cut+1:] + " " + next.line
			f := face(-prev.px)
			width := func(s string) int { return font.MeasureString(f, s).Ceil() }
			if width(shifted) > next.w {
				continue
			}
			if next.line != "♂" && width(shifted) >= width(prev.line) {
				continue
			}
			prev.line, next.line = prev.line[:cut], shifted
			moved = true
		}
		if !moved {
			return
		}
	}
}

func sectorRows(diameter, n, i int, s string, sound bool) []row {
	facesMu.Lock()
	defer facesMu.Unlock()
	s = strings.Join(strings.Fields(s), " ")
	radius := .348 * float64(diameter)
	y0 := -int(math.Round(radius * math.Cos(float64(i)*2*math.Pi/float64(n))))
	normal := max(12, int(math.Round(float64(diameter)*.024)))
	if sound {
		normal += 2
	}
	var best []row
	most := -1
	for px := normal; px >= max(12, normal-2); px-- {
		pitch := px + 2
		for count := 1; count <= 5; count++ {
			left := s
			var rows []row
			numbered := sound && count < 4
			for j := 0; j < count; j++ {
				y := y0 + (2*j-count+1)*pitch/2
				if numbered {
					y += pitch / 2
				}
				x, w := lineBox(diameter, n, i, y, px+2)
				if w < px*2 {
					break
				}
				part, rest := nextLine(left, face(-px), w, false)
				if j == count-1 && rest != "" {
					part, _ = nextLine(left, face(-px), w, true)
				}
				if part == "" {
					break
				}
				rows = append(rows, row{diameter/2 + x, diameter/2 + y + px/3, w, px, part, false})
				left = rest
				if left == "" {
					break
				}
			}
			if len(rows) == 0 || len(rows) != count && left != "" {
				continue
			}
			balance(rows)
			if numbered {
				y := y0 - (count+1)*pitch/2
				x, w := lineBox(diameter, n, i, y, px)
				if w > px*2 {
					rows = append(rows, row{diameter/2 + x, diameter/2 + y + px/4, w, px - 3, fmt.Sprintf("%02d", i+1), true})
				}
			}
			if left == "" {
				return rows
			}
			covered := utf8.RuneCountInString(s) - utf8.RuneCountInString(left)
			if covered > most {
				best = rows
				most = covered
			}
		}
	}
	return best
}
func (d *Dial) label(m *image.RGBA, i int, on bool) {
	for _, line := range d.layout[i] {
		c := color.RGBA{255, 253, 255, 255}
		if line.number {
			c = accents[d.Key]
		}
		if on {
			c = ink
		}
		text(m, line.x, line.y, line.w, -line.px, line.line, c)
	}
}
func (d *Dial) Frame(slot int, held bool) *image.RGBA {
	return d.FrameInto(nil, slot, held)
}

// FrameInto is for the single-threaded overlay paint loop. The caller owns
// the scratch image, including after BGRA has swapped its color channels.
func (d *Dial) FrameInto(m *image.RGBA, slot int, held bool) *image.RGBA {
	if m == nil || m.Bounds() != d.base.Bounds() || m.Stride != d.base.Stride || len(m.Pix) != len(d.base.Pix) {
		m = image.NewRGBA(d.base.Bounds())
	}
	copy(m.Pix, d.base.Pix)
	size := m.Bounds().Dx()
	scale := func(v int) int { return int(math.Round(float64(v*size) / Size)) }
	center := func(y, w, px int, s string, c color.RGBA) { text(m, size/2, scale(y), scale(w), scale(px), s, c) }
	// Reserve the same text area for every phrase in this wheel.
	center(253, 148, -13, d.channel(), accents[d.Key])
	if slot > 0 && slot <= len(d.Labels) {
		for _, p := range d.spans[slot] {
			q := m.Pix[p.offset : p.offset+4]
			q[0], q[1], q[2], q[3] = p.active.R, p.active.G, p.active.B, p.active.A
		}
		d.label(m, slot-1, true)
		for i, l := range d.preview[slot-1] {
			center(326-(d.previewRows-1)*10+20*i, 173, -16, l, paper)
		}
		hint := "Отпусти клавишу"
		if d.English {
			hint = "Release key"
		}
		if d.Hint != "" {
			hint = d.Hint
		}
		center(395, 146, 14, hint, slate)
	} else {
		main, sub := "Удерживай", "F8   /   F10   /   F11"
		if d.English {
			main = "Hold"
		}
		if held {
			main = "Отмена"
			sub = "Выбери сектор"
			if d.English {
				main, sub = "Cancel", "Select a sector"
			}
			if d.Hint != "" {
				sub = d.Hint
			}
		}
		center(330, 210, -30, main, paper)
		center(395, 146, 14, sub, slate)
	}
	return m
}

func Screen(d *Dial, slot int, held bool, pack, result string) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, Width, Height))
	fill(m, 0, 0, Width, Height, ink)
	fill(m, 22, 17, 5, 20, accents[d.Key])
	text(m, 103, 33, 151, -18, "MorphWheels", paper)
	text(m, 371, 31, 230, -13, strings.ToUpper(pack)+" MASTER", slate)
	text(m, 613, 31, 215, -12, "TAB   /   СМЕНА ПАКА", slate)
	draw.Draw(m, image.Rect(48, 40, 688, 680), d.Frame(slot, held), image.Point{}, draw.Over)
	for i, k := range []wheel.Key{wheel.All, wheel.Team, wheel.Sound} {
		x := 30 + i*227
		c := slate
		if d.Key == k {
			c = accents[k]
		}
		fill(m, x, 682, 219, 1, c)
		text(m, x+110, 705, 217, -13, []string{"F8  ·  ОБЩИЙ", "F10  ·  КОМАНДА", "F11  ·  ЗВУК"}[i], c)
	}
	text(m, 368, 740, 700, 15, result, paper)
	return m
}

// BGRA returns a native 32-bit buffer. Input and output use premultiplied alpha.
func BGRA(m *image.RGBA) []byte {
	b := m.Pix
	for i := 0; i < len(b); i += 4 {
		b[i], b[i+2] = b[i+2], b[i]
	}
	return b
}
