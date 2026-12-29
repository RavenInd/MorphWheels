package board

import (
	"example.com/gachiduo/internal/audio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPacks(t *testing.T) {
	for _, name := range []string{"black", "white"} {
		f := "../../examples/" + name + ".md"
		p, e := Load(name, f, f, "../../packs/"+name+"/audio")
		if e != nil {
			t.Fatal(e)
		}
		if len(p.Team) != 10 || len(p.Voice) != 10 {
			t.Fatal(name)
		}
		for _, c := range p.Voice {
			if c.Seconds() <= 0 || c.Seconds() > 10 {
				t.Fatal(c.Name)
			}
		}
	}
}
func TestCounts(t *testing.T) {
	d := t.TempDir()
	for i := 0; i <= 11; i++ {
		if i > 0 {
			if e := os.WriteFile(filepath.Join(d, fmt.Sprint(i)+".WAV"), audio.Wave(make([]byte, 960)), 0600); e != nil {
				t.Fatal(e)
			}
		}
		clips, ce := LoadVoice(d)
		lines, le := Text([]byte("\ufeff\r\n" + strings.Repeat("  Рошан ♂ \r\n\n", i)))
		if i == 0 || i == 11 {
			if ce == nil || le == nil {
				t.Fatal(i)
			}
		} else if ce != nil || le != nil || len(clips) != i || len(lines) != i || clips[i-1].Name != fmt.Sprint(i) || lines[0] != "Рошан ♂" {
			t.Fatal(i, ce, le)
		}
	}
	if _, e := Text([]byte{0xfe, 0xff}); e == nil {
		t.Fatal("utf-8")
	}
}
