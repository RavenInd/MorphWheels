package render

import (
	"image"
	"image/color"
	"math"
)

// VoiceNotice reuses the transparent overlay surface. There are no
// sectors or mouse-dependent highlights. Repaint only on state changes.
func VoiceNotice(m *image.RGBA, size int, title, detail string, ready bool) *image.RGBA {
	if size < MinDiameter || size > MaxDiameter {
		size = DefaultDiameter
	}
	bounds := image.Rect(0, 0, size, size)
	if m == nil || m.Bounds() != bounds || m.Stride != size*4 {
		m = image.NewRGBA(bounds)
	} else {
		clear(m.Pix)
	}
	c := size / 2
	w := min(382, size*2/3)
	h := 75
	// Anti-aliased, rounded charcoal panel with a fine edge and soft shadow.
	for y := -h - 12; y <= h+18; y++ {
		for x := -w/2 - 16; x <= w/2+16; x++ {
			dx := math.Max(math.Abs(float64(x))-float64(w/2-24), 0)
			dy := math.Max(math.Abs(float64(y))-float64(h-24), 0)
			d := math.Hypot(dx, dy) - 24
			var px color.RGBA
			switch {
			case d < -1:
				px = rgba(32-float64(y)*.065, 29-float64(y)*.052, 39-float64(y)*.07, 249)
			case d <= 0:
				px = rgba(85, 72, 92, 235)
			case d < 1:
				px = rgba(85, 72, 92, 235-165*d)
			default:
				px = rgba(10, 6, 15, math.Max(0, 70-5*d))
			}
			m.SetRGBA(c+x, c+y, px)
		}
	}
	for i, half := range []int{4, 9, 6, 14, 9, 12, 5} {
		x := c + (i-3)*8
		bar := color.RGBA{uint8(190 + i*10), uint8(98 + i*7), uint8(238 - i*9), 255}
		if ready {
			bar = color.RGBA{107, 222, 190, 255}
		}
		fill(m, x-2, c-36-half, 5, 2*half+1, bar)
	}
	text(m, c, c+12, w-22, -23, title, paper)
	text(m, c, c+42, w-24, 15, detail, slate)
	return m
}
