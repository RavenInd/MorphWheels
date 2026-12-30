//go:build linux && amd64

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	paper = 0xf8f6fb
	grey  = 0xc1bdcb
	dim   = 0xa39daf
	pink  = 0xff91be
	coal  = 0x241d29
)

type canvas struct{ *image.RGBA }

func rgb(v int) color.RGBA { return color.RGBA{byte(v >> 16), byte(v >> 8), byte(v), 255} }
func mix(a, b int, t float64) int {
	t = max(0, min(t, 1))
	c, d := rgb(a), rgb(b)
	ch := func(x, y uint8) int { return int(float64(x)*(1-t) + float64(y)*t + .5) }
	return ch(c.R, d.R)<<16 | ch(c.G, d.G)<<8 | ch(c.B, d.B)
}
func (c canvas) panel(x, y, w, h, r, a, b int) {
	for v := 0; v < h*scale; v++ {
		col := rgb(mix(a, b, float64(v)/float64(h*scale)))
		t := max(0, r*scale-min(v, h*scale-1-v)-1)
		dx := r*scale - int(math.Round(math.Sqrt(float64(r*r*scale*scale-t*t))))
		row := c.Pix[(y*scale+v)*c.Stride:]
		for i := (x*scale + dx) * 4; i < ((x+w)*scale-dx)*4; i += 4 {
			row[i], row[i+1], row[i+2], row[i+3] = col.R, col.G, col.B, 255
		}
	}
}
func (c canvas) stroke(x, y, u, v, r float64, col int) {
	dx, dy := u-x, v-y
	for b := int((min(y, v) - r) * scale); b <= int((max(y, v)+r)*scale); b++ {
		for a := int((min(x, u) - r) * scale); a <= int((max(x, u)+r)*scale); a++ {
			px, py := (float64(a)+.5)/scale-x, (float64(b)+.5)/scale-y
			t := max(0, min(1, (dx*px+dy*py)/max(.00001, dx*dx+dy*dy)))
			if (px-dx*t)*(px-dx*t)+(py-dy*t)*(py-dy*t) <= r*r {
				c.SetRGBA(a, b, rgb(col))
			}
		}
	}
}

// Match the launcher's artwork. The release builder embeds both PNGs at
// the native 2x canvas resolution, so painting a frame only copies pixels.
var smallLogo, dialLogo = loadLogo(64), loadLogo(128)

func loadLogo(size int) image.Image {
	b, err := bundle.ReadFile(fmt.Sprintf("resources/MorphWheels-%d.png", size))
	if err != nil {
		return nil
	} // No staged assets in source-only tests.
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil || img.Bounds().Size() != image.Pt(size, size) {
		return nil
	}
	return img
}

func (c canvas) logo(x, y int, img image.Image) {
	if img == nil {
		return
	}
	p := image.Pt(x*scale, y*scale).Sub(img.Bounds().Size().Div(2))
	draw.Draw(c.RGBA, img.Bounds().Add(p), img, image.Point{}, draw.Over)
}

var faces = map[int]font.Face{}
var types [2]*opentype.Font

func face(sz int) font.Face {
	if v := faces[sz]; v != nil {
		return v
	}
	k := 0
	if sz < 0 {
		k = 1
	}
	if types[k] == nil {
		p, e := bundle.ReadFile([]string{"resources/Manrope_400Regular.ttf", "resources/Manrope_700Bold.ttf"}[k])
		if e != nil {
			p = [][]byte{goregular.TTF, gobold.TTF}[k]
		}
		types[k], _ = opentype.Parse(p)
	}
	face, _ := opentype.NewFace(types[k], &opentype.FaceOptions{Size: math.Abs(float64(sz)) * scale, DPI: 72, Hinting: font.HintingFull})
	faces[sz] = face
	return face
}
func measure(s string, sz int) int {
	return (font.MeasureString(face(sz), s).Ceil() + scale - 1) / scale
}
func (c canvas) text(x, y, sz, col int, s string) int {
	d := font.Drawer{Dst: c.RGBA, Src: image.NewUniform(rgb(col)), Face: face(sz), Dot: fixed.P(x*scale, y*scale)}
	d.DrawString(s)
	return d.Dot.X.Round() / scale
}
func wrap(s string, sz, w int) (out []string) {
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && measure(line+" "+word, sz) > w {
			out = append(out, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		for _, r := range word {
			if measure(line+string(r), sz) > w && line != "" {
				out = append(out, line)
				line = ""
			}
			line += string(r)
		}
	}
	if line != "" {
		out = append(out, line)
	}
	return
}

var welcomeArt *image.RGBA

func (c canvas) dial() {
	const x = 505
	const y = 199
	if welcomeArt != nil {
		draw.Draw(c.RGBA, welcomeArt.Bounds(), welcomeArt, welcomeArt.Bounds().Min, draw.Src)
		return
	}
	rect := image.Rect((x-145)*scale, (y-133)*scale, (x+145)*scale, (y+132)*scale)
	for j := rect.Min.Y; j < rect.Max.Y; j++ {
		for i := rect.Min.X; i < rect.Max.X; i++ {
			u, v := float64(i)/scale-x, float64(j)/scale-y
			r, a := math.Hypot(u, v), math.Atan2(v, u)+math.Pi*.5
			if a < 0 {
				a += math.Pi * 2
			}
			p := (v + 105) / 210
			col := mix(0x222128, 0x09090e, .8*max(0, 1-math.Abs(math.Hypot(u-5, v-9)-100)/26))
			glow := math.Exp(-(math.Pow((u-59)/55, 2) + math.Pow((v+72)/45, 2)))
			fade := min(1, max(0, min(145-math.Abs(u), 132-math.Abs(v))/30))
			col = mix(0x222128, mix(col, 0xff72b4, .32*glow), fade)
			if r < 109 {
				col = mix(0x494650, 0x13131a, p)
			}
			if r < 107 {
				col = mix(0x282831, 0x1e1d24, p)
			}
			if r < 101 {
				col = 0x121217
			}
			if r <= 97 && r >= 56 {
				part := a*5/math.Pi + .5
				d := math.Abs(part - math.Floor(part) - .5)
				active := part >= 1 && part < 2
				if (.5-d)*r*.628 > 1.85 {
					col = mix(0x484650, 0x2e2d37, p)
					if active {
						col = mix(0xffb098, 0xff5fbb, (v+93)/72)
					}
					if r > 95 && !active {
						col = mix(col, 0x686774, .48)
					}
					if math.Hypot(r-76.5, d*r*.628) < 3.7 {
						if active {
							col = coal
						} else {
							col = 0x9995a6
						}
					}
				}
			}
			if r < 52 {
				col = mix(0x4b4852, 0x17161f, p)
			}
			if r < 50 {
				col = mix(0x35343e, 0x202028, p)
			}
			c.SetRGBA(i, j, rgb(col))
		}
	}
	c.logo(x, y, dialLogo)
	welcomeArt = image.NewRGBA(rect)
	draw.Draw(welcomeArt, rect, c.RGBA, rect.Min, draw.Src)
}
func (c canvas) button(b button, m *model, i int) {
	r := b.rect
	x, y, w, h := r.Min.X, r.Min.Y, r.Dx(), r.Dy()
	hover := m.hit() == b.id
	down := m.pressed == b.id && hover
	if m.focus == i {
		c.panel(x-3, y-3, w+6, h+6, 17, 0xffb2cc, 0xf569b5)
	}
	if b.id == "close" {
		a := 0x222128
		if hover || m.focus == i {
			a = 0x494650
		}
		c.panel(x, y, w, h, 14, a, a)
		c.stroke(605, 37, 617, 49, 1.1, grey)
		c.stroke(605, 49, 617, 37, 1.1, grey)
		return
	}
	hi, lo, col := 0x3c3b45, 0x30303a, paper
	if b.id == "remove" {
		col = pink
	}
	if hover {
		hi, lo = 0x4b4855, 0x403d4a
	}
	if b.primary {
		hi, lo, col = 0xffabc1, 0xff79b1, coal
		if hover {
			hi, lo = 0xffc0cd, 0xff96bf
		}
	}
	if !down {
		c.panel(x+1, y+3, w, h, 15, 0x16151d, 0x151419)
		c.panel(x-1, y-1, w+1, h+1, 15, mix(hi, paper, .16), lo)
	} else {
		y++
		hi, lo = lo, hi
	}
	c.panel(x, y, w, h, 15, hi, lo)
	label := b.label
	if b.id == "copy" && m.note != "" {
		label = m.note
	}
	size := -16
	if h < 45 {
		size = -14
	}
	c.text(x+(w-measure(label, size))/2, y+h/2+5, size, col, label)
}
func (c canvas) paint(m *model) {
	c.panel(0, 0, width, height, 0, 0x222128, 0x222128)
	c.logo(58, 43, smallLogo)
	end := c.text(87, 50, -19, paper, "Morph")
	c.text(end, 50, -19, pink, "Wheels")
	c.text(411, 48, -13, dim, "NixOS   /   Hyprland")
	if m.page != "welcome" {
		c.panel(42, 81, 580, 1, 0, 0x3c3a44, 0x3c3a44)
	}
	switch m.page {
	case "welcome":
		c.dial()
		c.text(42, 123, -13, pink, "0.22.0   /   СБОРКА 30")
		c.text(40, 175, -39, paper, "Колёса чата")
		c.text(40, 222, -39, pink, "для Dota 2")
		c.text(42, 265, 17, grey, "Настроим Dota 2 в Steam и запуск")
		c.text(42, 291, 17, grey, "в фоне при входе в Hyprland.")
		c.panel(42, 331, 580, 49, 14, 0x19191f, 0x1d1c23)
		c.panel(61, 352, 8, 8, 4, pink, pink)
		c.text(82, 361, 15, grey, "Закрой игры. Если нужно, мастер перезапустит Steam.")
	case "upgrade":
		c.text(42, 126, -13, pink, "NIXOS    /    0.22.0   ·   30")
		c.text(41, 171, -30, paper, "Установлена другая сборка")
		c.text(42, 213, 17, grey, "Закрой игры и заверши MorphWheels через меню.")
		c.text(42, 240, 17, grey, "Личные паки и настройки сохранятся. При необходимости")
		c.text(42, 267, 17, grey, "Steam перезапустится.")
	case "ready":
		c.text(41, 132, -30, paper, "MorphWheels установлен")
		login := map[string]string{"on": "Включён при входе в систему", "off": "Выключен в настройках", "blocked": "Проверь файлы автозапуска"}[m.login]
		if login == "" {
			login = "Требуется настройка"
		}
		details := map[string][2]string{
			"on":       {"Интеграция Dota 2 включена", "Открой клиент, выбери пак и запусти Dota 2 через Steam."},
			"busy":     {"Клиент занят", "Закрой игры и нажми «Повторить». Если не поможет, выйди из Steam."},
			"game":     {"Запущена игра", "Заверши игру и нажми «Повторить». Steam можно оставить открытым."},
			"manual":   {"Нужен выход из Steam", "Выбери в Steam «Выход», затем нажми «Повторить»."},
			"timeout":  {"Steam не закрылся за 40 секунд", "Проверь окна Steam, выйди из клиента и нажми «Повторить»."},
			"multiple": {"Найдено несколько профилей", "Выбери аккаунт, с которого будешь играть в Dota 2."},
			"missing":  {"Профиль Dota 2 не найден", "Запусти Dota 2 один раз, выйди из игры и нажми «Повторить»."},
			"custom":   {"Особые параметры запуска", "Добавь " + flag + " вручную в свойствах Dota 2."},
			"write":    {"Не удалось сохранить параметр", "Закрой Steam или добавь " + flag + " вручную."},
			"gsi":      {"Проверь папку Dota 2", "Не удалось подтвердить файл интеграции. Проверь доступ к игре."},
			"upgrade":  {"Доступна автонастройка", "Закрой игры и MorphWheels. При обновлении Steam может перезапуститься."},
			"pending":  {"Ожидает настройки", "Заверши игры и нажми «Настроить». Steam можно оставить открытым."},
		}[m.steam]
		if m.job == "status" && m.steam == "busy" {
			details = [2]string{"Требуется настройка", "Закрой игры. При повторной настройке мастер может перезапустить Steam."}
		}
		if details[0] == "" {
			details = [2]string{"Проверь настройки", "Закрой Steam и повтори настройку."}
		}
		c.panel(42, 161, 580, 93, 16, 0x17161c, 0x1a1920)
		status := func(y int, label, value string, success bool) {
			col := pink
			if success {
				col = paper
			}
			c.text(61, y, 15, dim, label)
			c.text(216, y, -16, col, value)
		}
		status(193, "Автозапуск", login, m.login == "on")
		status(231, "Steam", details[0], m.steam == "on")
		sz := 16
		if measure(details[1], sz) > 580 {
			sz = 15
		}
		c.text(42, 284, sz, grey, details[1])
		if m.steam == "on" && m.login != "blocked" {
			c.text(42, 323, 15, dim, "Автозапуск можно отключить в настройках MorphWheels.")
		}
		note := map[string]string{
			"restored":   "Steam снова запущен.",
			"failed":     "Не удалось снова открыть Steam. Запусти его вручную.",
			"unverified": "Запуск Steam не подтверждён. Проверь клиент и при необходимости открой его.",
		}[m.session]
		col := dim
		if m.session == "failed" || m.session == "unverified" {
			col = pink
		}
		if note == "" {
			note = "Игру по-прежнему можно запускать напрямую из Steam."
		}
		c.text(42, 375, 14, col, note)
	case "profiles":
		c.text(41, 133, -30, paper, "Профиль Dota 2")
		c.text(42, 174, 16, grey, "Проверь числовой ID аккаунта. Изменим только выбранный профиль.")
		c.panel(42, 209, 580, 76, 17, 0x14141a, 0x1b1a21)
		if len(m.profiles) > m.index {
			c.text(62, 256, -21, pink, "ID   "+m.profiles[m.index])
		}
		c.text(42, 331, 16, grey, "Закрой игры. Для настройки мастер может перезапустить Steam.")
	case "tools":
		c.text(42, 133, -30, paper, "Управление")
		c.text(42, 355, 15, grey, "При открытом клиенте можно назначить F8, F10, F11 и при наличии F7.")
		c.text(42, 378, 15, grey, "Занятые клавиши и конфиг Hyprland останутся без изменений.")
	case "keep":
		c.text(42, 152, -27, paper, "Проверь библиотеку")
		c.text(42, 209, 17, grey, "Не удалось подготовить очистку стандартных паков.")
		c.text(42, 239, 17, grey, "Можно отменить удаление или удалить приложение,")
		c.text(42, 269, 17, grey, "оставив library.json и library.json.bak без изменений.")
		c.text(42, 327, 15, dim, "Файлы останутся в папке конфигурации GachiDuo.")
	case "remove":
		c.text(42, 152, -30, paper, "Удалить MorphWheels?")
		c.text(42, 209, 17, grey, "Сначала выйди из Dota 2, Steam и MorphWheels.")
		c.text(42, 239, 17, grey, "Удалим приложение, ярлык и автозапуск.")
		c.text(42, 269, 17, pink, "Настройки и пользовательские паки сохранятся.")
		c.text(42, 327, 15, dim, "Мастер отменит свою правку Steam, если параметры")
		c.text(42, 350, 15, dim, "запуска с тех пор не менялись.")
	case "busy":
		c.text(41, 158, -30, paper, headings[m.job])
		c.text(42, 228, 17, grey, m.stage)
		c.panel(42, 256, 580, 9, 4, 0x14141a, 0x15151f)
		offset := int(213 * (1 - math.Cos(float64(m.tick)*.135)))
		c.panel(42+offset, 256, 154, 9, 4, 0xffb6b0, 0xf857b5)
		d := int(time.Since(m.started).Seconds())
		c.text(42, 316, 16, grey, fmt.Sprintf("Прошло  %02d:%02d", d/60, d%60))
		if m.session == "closing" {
			c.text(42, 359, 15, dim, "Если Steam просит подтверждение, ответь в его окне.")
		} else if m.session == "opening" {
			c.text(42, 359, 15, dim, "Проверяем, запустился ли клиент Steam.")
		} else if m.job == "install" || m.job == "repair" {
			c.text(42, 359, 15, dim, "Первая установка может занять несколько минут.")
		}
	case "result":
		col := paper
		if m.failed {
			col = pink
		}
		c.text(42, 133, -29, col, m.title)
		c.panel(42, 160, 580, 211, 16, 0x15151c, 0x1b1a21)
		for i, s := range m.rows[m.scroll:min(len(m.rows), m.scroll+8)] {
			ink := grey
			if strings.HasPrefix(s, "!") || strings.HasPrefix(s, "Ошибка") {
				ink = pink
			}
			c.text(58, 190+i*23, 14, ink, s)
		}
		if n := len(m.rows); n > 8 {
			c.text(42, 391, 13, dim, "Прокрути список мышью или стрелками")
			h := max(10, 182*8/n)
			c.panel(610, 174+(182-h)*m.scroll/(n-8), 4, h, 2, pink, pink)
		}
	}
	for i, b := range m.buttons {
		c.button(b, m, i)
	}
}
