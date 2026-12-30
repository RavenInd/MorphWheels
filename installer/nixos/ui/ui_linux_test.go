//go:build linux && amd64

package main

import (
	"bytes"
	"image"
	"io"
	"strings"
	"testing"
)

func TestPages(t *testing.T) {
	m := &model{}
	c := canvas{image.NewRGBA(image.Rect(0, 0, width*scale, height*scale))}
	for _, page := range []string{"welcome", "upgrade", "ready", "tools", "remove", "keep", "busy", "result", "profiles"} {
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

func TestDifferentPackageRequiresExplicitUpdate(t *testing.T) {
	m := &model{job: "status"}
	m.show("busy")
	m.update(change{line: "MW_PACKAGE=different"})
	m.update(change{done: true})
	if m.page != "upgrade" || m.job != "status" || m.buttons[0].id != "repair" {
		t.Fatalf("unexpected page %s, job %s", m.page, m.job)
	}
	m.mouse = image.Pt(130, 322)
	if m.hit() != "launch" {
		t.Fatal("cannot keep using current installation")
	}
	m.job = "repair"
	m.update(change{done: true, err: io.ErrUnexpectedEOF})
	if !m.differentPackage || !m.failed {
		t.Fatal("failed repair was treated as upgrade")
	}
	m.update(change{done: true})
	if m.differentPackage || m.page != "ready" || m.buttons[0].id != "launch" {
		t.Fatal("repair did not clear update prompt")
	}
}

func TestCurrentPackageKeepsSteamSetup(t *testing.T) {
	m := &model{job: "status"}
	m.update(change{line: "MW_STEAM=on"})
	m.update(change{done: true})
	if m.page != "ready" || m.steam != "on" || m.buttons[0].id != "launch" {
		t.Fatal("offered update for current package")
	}
}

func TestStagedInstallerArtwork(t *testing.T) {
	if _, err := bundle.Open("resources/setup.run"); err == nil && (smallLogo == nil || dialLogo == nil) {
		t.Fatal("missing or invalid MorphWheels icons in packaged setup")
	}
}

func TestLibraryFailureOffersExplicitChoice(t *testing.T) {
	m := &model{job: "uninstall"}
	m.show("busy")
	m.update(change{line: "MW_LIBRARY=keep"})
	m.update(change{done: true, err: io.ErrUnexpectedEOF})
	if m.page != "keep" || m.buttons[0].id != "tools" || m.buttons[1].id != "uninstallKeep" {
		t.Fatal(m.page)
	}
	m.key(28)
	if m.page != "keep" {
		t.Fatal("default action destructive")
	}
	m.key(1)
	if m.page != "tools" {
		t.Fatal("cannot cancel")
	}
	m = &model{job: "uninstall"}
	m.update(change{done: true, err: io.ErrUnexpectedEOF})
	if m.page != "result" || !m.failed {
		t.Fatal("unrelated failure offered a bypass")
	}
}
