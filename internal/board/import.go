package board

import (
	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/wheel"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

type Pack struct {
	Role      string
	Team, All []string
	Voice     []audio.Clip
}

func (p *Pack) Labels(key wheel.Key) []string {
	switch key {
	case wheel.All:
		return p.All
	case wheel.Team:
		return p.Team
	}
	out := make([]string, len(p.Voice))
	for i, c := range p.Voice {
		out[i] = c.Name
	}
	return out
}
func Text(b []byte) ([]string, error) {
	if !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
		return nil, fmt.Errorf("нужен текст в UTF-8")
	}
	var lines []string
	for _, line := range strings.Split(strings.ReplaceAll(strings.TrimPrefix(string(b), "\uFEFF"), "\r", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) < 1 || len(lines) > 10 {
		return nil, fmt.Errorf("ожидается от 1 до 10 фраз, найдено %d", len(lines))
	}
	return lines, nil
}
func read(path string, limit int) ([]byte, error) {
	info, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return nil, fmt.Errorf("%s: нужен обычный файл не больше %d байт", path, limit)
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if len(b) > limit {
		return nil, fmt.Errorf("слишком большой файл")
	}
	return b, e
}
func LoadText(path string) ([]string, error) {
	if !strings.EqualFold(filepath.Ext(path), ".md") {
		return nil, fmt.Errorf("нужен .md")
	}
	b, e := read(path, 1<<20)
	if e != nil {
		return nil, e
	}
	return Text(b)
}
func natural(a, b string) bool {
	x, y := strings.ToLower(a), strings.ToLower(b)
	digits := func(s string) int {
		i := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return i
	}
	for len(x) > 0 && len(y) > 0 {
		i, j := digits(x), digits(y)
		if i > 0 && j > 0 {
			p, q := strings.TrimLeft(x[:i], "0"), strings.TrimLeft(y[:j], "0")
			if len(p) != len(q) {
				return len(p) < len(q)
			}
			if p != q {
				return p < q
			}
			x, y = x[i:], y[j:]
			continue
		}
		if x[0] != y[0] {
			return x[0] < y[0]
		}
		x, y = x[1:], y[1:]
	}
	if x == y {
		return a < b
	}
	return x < y
}
func LoadVoice(dir string) ([]audio.Clip, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		switch strings.ToLower(filepath.Ext(e.Name())) {
		case ".mp3", ".wav":
			names = append(names, e.Name())
		}
	}
	if len(names) < 1 || len(names) > 10 {
		return nil, fmt.Errorf("ожидается от 1 до 10 WAV/MP3, найдено %d", len(names))
	}
	sort.Slice(names, func(i, j int) bool { return natural(names[i], names[j]) })
	clips := make([]audio.Clip, 0, len(names))
	for _, name := range names {
		b, e := read(filepath.Join(dir, name), audio.MaxFile)
		if e != nil {
			return nil, e
		}
		ext := filepath.Ext(name)
		pcm, e := audio.Decode(b, strings.ToLower(ext))
		if e != nil {
			return nil, fmt.Errorf("%s: %w", name, e)
		}
		title := strings.TrimSuffix(name, ext)
		if strings.HasPrefix(title, "G65_") {
			if fields := strings.SplitN(title, "_", 4); len(fields) == 4 {
				title = fields[3]
			}
		}
		clips = append(clips, audio.Clip{Name: title, PCM: pcm})
	}
	return clips, nil
}
func Load(role, team, all, dir string) (*Pack, error) {
	p := &Pack{Role: role}
	var e error
	if p.Team, e = LoadText(team); e != nil {
		return nil, fmt.Errorf("команда: %w", e)
	}
	if p.All, e = LoadText(all); e != nil {
		return nil, fmt.Errorf("общий чат: %w", e)
	}
	if p.Voice, e = LoadVoice(dir); e != nil {
		return nil, fmt.Errorf("звук: %w", e)
	}
	return p, nil
}
