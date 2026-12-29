package wheel

import (
	"encoding/json"
	"math"
	"os"
	"testing"
	"time"
)

func TestFixtures(t *testing.T) {
	total := 0
	for _, file := range []string{"geometry", "adaptive"} {
		b, e := os.ReadFile("testdata/" + file + ".json")
		if e != nil {
			t.Fatal(e)
		}
		var cases []struct {
			Count, Slot  int
			Size, DX, DY float64
		}
		if err := json.Unmarshal(b, &cases); err != nil {
			t.Fatal(err)
		}
		for _, c := range cases {
			n := c.Count
			if file == "geometry" {
				n = 10
			}
			if got := Slot(n, c.Size, c.DX, c.DY); got != c.Slot {
				t.Errorf("%+v got %v", c, got)
			}
			total++
		}
	}
	if total != 534 {
		t.Fatal(total)
	}
	t.Logf("%d matched", total)
}
func TestGesture(t *testing.T) {
	now := time.Now()
	p := Point{0, -200}
	for _, name := range []string{"valid", "no-move", "center", "outside", "escape", "focus", "repeat", "wrong", "overlap", "timeout", "rollback", "missing", "lost-on-up", "movement"} {
		t.Run(name, func(t *testing.T) {
			g := Gesture{}
			o := Point{}
			if name == "no-move" {
				o = p
			}
			if name == "movement" {
				o = Point{0, -183}
			}
			g.Down(Team, 3, 640, o, now, true)
			g.Move(p, now, true)
			want := 0
			end := p
			switch name {
			case "valid":
				want = 1
			case "center":
				end = Point{}
			case "outside":
				end = Point{0, 410}
			case "escape":
				g.Cancel()
			case "focus":
				g.Move(p, now, false)
				g.Move(p, now, true)
			case "repeat":
				g.Down(Team, 3, 640, p, now, true)
				want = 1
			case "wrong":
				if g.Up(All, p, now, true) != 0 {
					t.Fatal("wrong")
				}
				want = 1
			case "overlap":
				g.Down(All, 2, 640, p, now, true)
				g.Up(All, p, now, true)
			case "timeout":
				g.Move(p, now.Add(Timeout), true)
			case "rollback":
				g.Move(p, now.Add(-1), true)
			case "missing":
				g.Cancel()
				g.Down(Team, 3, 640, o, now, true)
			}
			if got := g.Up(Team, end, now, name != "lost-on-up"); got != want {
				t.Fatalf("got %d want %d", got, want)
			}
			if g.Up(Team, p, now, true) != 0 {
				t.Fatal("double release")
			}
			g.Down(Team, 1, 640, Point{}, now, true)
			if g.Up(Team, p, now, true) != 1 {
				t.Fatal("did not rearm")
			}
		})
	}
}
func TestInvalid(t *testing.T) {
	for _, n := range []int{0, 11, -1} {
		if Slot(n, 700, 0, 200) != 0 {
			t.Fatal(n)
		}
	}
	if Slot(1, 700, math.NaN(), 0) != 0 || Slot(2, 0, 10, 20) != 0 {
		t.Fatal("invalid geometry")
	}
}
func BenchmarkLocate(b *testing.B) {
	for b.Loop() {
		Slot(10, 640, 170, -121)
	}
}

func TestSeamHysteresis(t *testing.T) {
	now := time.Now()
	for n := 1; n <= 10; n++ {
		step := 360 / float64(n)
		for i := 1; i <= n; i++ {
			for _, dir := range []float64{-1, 1} {
				var g Gesture
				g.Down(Team, n, 640, Point{}, now, true)
				pt := func(deg float64) Point {
					a := (step*float64(i-1) + dir*deg) * math.Pi / 180
					return Point{205 * math.Sin(a), -205 * math.Cos(a)}
				}
				g.Move(pt(0), now, true)
				for _, offset := range []float64{-1, 0, 2, -1, 2.4} {
					g.Move(pt(step/2+offset), now, true)
					if g.Selected != i {
						t.Fatalf("n=%d sector=%d dir=%v offset=%v changed to %d", n, i, dir, offset, g.Selected)
					}
				}
				saved := g
				if saved.Up(Team, pt(step/2), now, true) != i {
					t.Fatal("seam lost on release")
				}
				saved = g
				if saved.Up(Team, Point{}, now, true) != 0 || StableSlot(n, 640, 400, 0, i) != 0 || StableSlot(n, 640, 30, 0, i) != 0 {
					t.Fatal("failed to cancel")
				}
				want := (i-1+int(dir)+n)%n + 1
				if got := g.Up(Team, pt(step/2+3), now, true); got != want {
					t.Fatalf("got %d want %d", got, want)
				}
			}
		}
	}
}
func BenchmarkStableSlot(b *testing.B) {
	for i := 0; i < b.N; i++ {
		StableSlot(10, 640, float64(60+i%10), -200, 1)
	}
}
