package render

import (
	"bytes"
	"example.com/gachiduo/internal/wheel"
	"golang.org/x/image/font"
	"image"
	"math"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestStockMessages(t *testing.T) {
	for _, id := range []string{"black", "white"} {
		b, e := os.ReadFile("../../examples/" + id + ".md")
		if e != nil {
			t.Fatal(e)
		}
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(lines) != 10 {
			t.Fatal(len(lines))
		}
		for i, s := range lines {
			rows := sectorRows(DefaultDiameter, 10, i, s, false)
			var parts []string
			for _, line := range rows {
				parts = append(parts, line.line)
			}
			if strings.Join(parts, " ") != strings.TrimSpace(s) {
				t.Errorf("%s/%d: %q", id, i, parts)
			}
		}
	}
}
func TestLayoutBounds(t *testing.T) {
	for d := MinDiameter; d <= MaxDiameter; d += Step {
		for n := 1; n <= 10; n++ {
			for i := 0; i < n; i++ {
				for _, sound := range []bool{false, true} {
					s := strings.Repeat("Длинная фраза для проверки. ", 17)
					if sound {
						s = "Звук"
					}
					rows := sectorRows(d, n, i, s, sound)
					if len(rows) == 0 || len(rows) > 5 {
						t.Fatalf("empty or overflowing %d %d %d", d, n, i)
					}
					if !sound && !strings.HasSuffix(rows[len(rows)-1].line, "…") {
						t.Fatal("no ellipsis")
					}
					for _, r := range rows {
						if !utf8.ValidString(r.line) || r.line == "" || font.MeasureString(face(-r.px), r.line).Ceil() > r.w {
							t.Fatalf("overflow %+v", r)
						}
						for _, x := range []int{r.x - r.w/2, r.x + r.w/2} {
							for _, y := range []int{r.y - r.px*4/5, r.y + r.px/5} {
								if wheel.Slot(n, float64(d), float64(x-d/2), float64(y-d/2)) != i+1 {
									t.Fatalf("outside %d %d %d %+v", d, n, i, r)
								}
							}
						}
					}
				}
			}
		}
	}
}
func TestLayerAlpha(t *testing.T) {
	for _, d := range []int{480, 576, 800} {
		dial := NewSized(wheel.Team, []string{"Привет", "GG"}, d)
		off, on := dial.Frame(0, true), dial.Frame(1, true)
		if off.RGBAAt(d/2, d/10).A != 193 || on.RGBAAt(d/2, d/10).A < 230 || on.RGBAAt(0, 0).A != 0 || on.RGBAAt(d/2, d/2).A != 255 {
			t.Fatal("opacity")
		}
		if on.RGBAAt(d/2, 2).A <= off.RGBAAt(d/2, 2).A {
			t.Fatal("halo")
		}
		buf := BGRA(on)
		for j := 0; j < len(buf); j += 4 {
			if max(buf[j], buf[j+1], buf[j+2]) > buf[j+3] {
				t.Fatalf("invalid alpha %d %v", d, buf[j:j+4])
			}
		}
		for i := 0; i < 9; i++ {
			a := float64(i) * math.Pi / 5
			if dial.base.RGBAAt(d/2+int(.18*float64(d)*math.Cos(a)), d/2+int(.18*float64(d)*math.Sin(a))).A == 0 {
				t.Fatal("empty center")
			}
		}
	}
}

func TestReusedFrameMatchesFreshPixels(t *testing.T) {
	var scratch *image.RGBA
	for _, diameter := range []int{480, 576, 800, 576} {
		d := NewSized(wheel.Team, []string{"One", "Two", "Три"}, diameter)
		for _, slot := range []int{1, 3, 2, 0, 3, 0} {
			prev := scratch
			scratch = d.FrameInto(scratch, slot, true)
			if prev != nil && prev.Bounds() == scratch.Bounds() && prev != scratch {
				t.Fatal("same size reallocated")
			}
			if !bytes.Equal(scratch.Pix, d.Frame(slot, true).Pix) {
				t.Fatal("stale pixels")
			}
			BGRA(scratch)
		}
	}
}

func TestConcurrentLabels(t *testing.T) {
	const label = "Одновременная проверка"
	done := make(chan bool, 6)
	for i := 0; i < cap(done); i++ {
		go func() {
			m := image.NewRGBA(image.Rect(0, 0, 190, 40))
			for n := 0; n < 30; n++ {
				text(m, 95, 24, 180, -16, label, ink)
				if len(wrap(label, 100, 4, -16)) == 0 || len(sectorRows(576, 5, 1, label, true)) == 0 {
					done <- false
					return
				}
			}
			done <- true
		}()
	}
	for i := 0; i < cap(done); i++ {
		if !<-done {
			t.Error("missing label")
		}
	}
}

func TestStableCenterOnHover(t *testing.T) {
	for _, size := range []int{480, 576, 800} {
		d := NewSized(wheel.Team, []string{"GG", "GG " + strings.Repeat("команда ", 14)}, size)
		d.Hint = "Чат · ENTER"
		if d.previewRows != len(d.preview[1]) || d.previewRows < 3 {
			t.Fatal("expected a multiline preview")
		}
		idle, short, long := d.Frame(0, true), d.Frame(1, true), d.Frame(2, true)
		// Compare the inner header and hint. No text in these bands should
		// move or change its truncation when entering or leaving a sector.
		for _, band := range [][2]int{{237, 263}, {379, 401}} {
			for y := band[0] * size / Size; y < band[1]*size/Size; y++ {
				for x := 265 * size / Size; x < 375*size/Size; x++ {
					if idle.RGBAAt(x, y) != short.RGBAAt(x, y) || idle.RGBAAt(x, y) != long.RGBAAt(x, y) {
						t.Fatalf("moving caption at size %d, %d,%d", size, x, y)
					}
				}
			}
		}
	}
}
