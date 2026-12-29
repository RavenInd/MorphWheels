//go:build linux && amd64

package main

import (
	"bytes"
	"image"
	"strings"
	"testing"
)

func TestPages(t *testing.T) {
	m := &model{}
	c := canvas{image.NewRGBA(image.Rect(0, 0, width*scale, height*scale))}
	for _, page := range []string{"welcome", "ready", "tools", "remove", "busy", "result"} {
		m.show(page)
		m.job = "install"
		m.rows = []string{"Проверка"}
		c.paint(m)
		for i, b := range m.buttons {
			if !b.rect.In(image.Rect(0, 0, width, height)) {
				t.Fatal(page, b.id)
			}
			for _, other := range m.buttons[i+1:] {
				if b.rect.Overlaps(other.rect) {
					t.Fatalf("%s overlap %s %s", page, b.id, other.id)
				}
			}
			m.mouse = b.rect.Min.Add(image.Pt(3, 3))
			if m.hit() != b.id {
				t.Fatal(page, b.id)
			}
		}
	}
}
func TestConfirm(t *testing.T) {
	m := &model{}
	m.show("tools")
	m.act("remove")
	if m.page != "remove" {
		t.Fatal("unexpected immediate uninstall")
	}
	m.key(28)
	m.key(15)
	m.key(28)
	if m.page != "tools" || m.quit {
		t.Fatal("cancel deletion")
	}
	m.show("busy")
	m.act("uninstall")
	m.key(1)
	if m.job != "" || m.quit {
		t.Fatal("operation interrupted or doubled")
	}
}
func TestDiagnostics(t *testing.T) {
	if s := readable("F8 · привязка уже есть. Не меняю. Цель MorphWheels — test:all"); strings.Contains(s, "test:") || !strings.Contains(s, "без изменений") {
		t.Fatal(s)
	}
	if !strings.Contains(readable("F10 → test:team"), "назначена") {
		t.Fatal("binding")
	}
	for _, s := range wrap("Текст для проверки "+strings.Repeat("слово", 90), 14, 535) {
		if measure(s, 14) > 535 {
			t.Fatal("overflow")
		}
	}
}
func TestMalformedFrame(t *testing.T) {
	for _, bad := range []string{"", "123456", "\x01\x00\x00\x00\x00\x00\x02\x00"} {
		if recv(bytes.NewBufferString(bad)).err == nil {
			t.Fatal("short frame")
		}
	}
}

func TestSteamProgress(t *testing.T) {
	m := &model{job: "install"}
	m.show("busy")
	for _, id := range []string{"closing", "editing", "opening", "restored"} {
		m.update(change{line: "MW_SESSION=" + id})
		if !strings.Contains(m.stage, map[string]string{"editing": "Dota 2", "closing": "Steam", "opening": "Steam", "restored": "Steam"}[id]) {
			t.Fatal(m.stage)
		}
	}
	m.update(change{line: "MW_STEAM=on"})
	m.update(change{done: true})
	if m.page != "ready" || m.session != "restored" || m.steam != "on" {
		t.Fatal("missing final status")
	}
}
