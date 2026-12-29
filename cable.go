package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"example.com/gachiduo/internal/audio"
)

const cablePending = "cable-setup.pending"

func isCableSink(name string) bool {
	return strings.Contains(strings.ToLower(name), "vb-audio") && vbRender.MatchString(name)
}

var vbRender = regexp.MustCompile(`(?i)\bcable input\b`)
var vbCapture = regexp.MustCompile(`(?i)\bcable output\b`)

// Require the base version in both directions. Do not use the first speaker
// or mix an A/B, C/D or other vendor's similarly named endpoint.
func cableEndpoints(devices []audio.Endpoint) (string, bool) {
	var id string
	var render, capture int
	for _, d := range devices {
		name := strings.ToLower(d.Name)
		if !strings.Contains(name, "vb-audio") || d.ID == "" {
			continue
		}
		if !d.Input && vbRender.MatchString(name) {
			render++
			id = d.ID
		}
		if d.Input && vbCapture.MatchString(name) {
			capture++
		}
	}
	if render == 1 && capture == 1 {
		return id, true
	}
	return "", render+capture > 0
}

func applyPendingCable(dir string, s *session, list func() ([]audio.Endpoint, error)) (*session, string) {
	marker := filepath.Join(dir, cablePending)
	st, e := os.Lstat(marker)
	if e != nil || !st.Mode().IsRegular() {
		return s, ""
	}
	if st.Size() != 8 {
		return s, ""
	}
	if token, err := os.ReadFile(marker); err != nil || string(token) != "route-v1" {
		return s, ""
	}
	if time.Since(st.ModTime()) > 14*24*time.Hour {
		os.Remove(marker)
		return s, ""
	}
	l := s.lib
	if l.Options.Direct || l.Options.Output != "" || l.Options.Mic != "" || l.Options.Monitor != "" || l.Options.Virtual {
		os.Remove(marker)
		return s, "Сохранён ранее выбранный аудиовыход"
	}
	devices, e := list()
	if e != nil {
		return s, "Не удалось проверить VB-CABLE. Перезапусти MorphWheels"
	}
	output, _ := cableEndpoints(devices)
	if output == "" {
		return s, "Нет активной пары VB-CABLE. Перезагрузи Windows и проверь устройства"
	}
	l.Options.Output = output
	l.Options.LocalPTT = false
	if l.Revision > 1 {
		l.Revision++
	}
	next, e := compile(l)
	if e != nil || saveLibrary(filepath.Join(dir, "library.json"), l) != nil {
		return s, "Не удалось сохранить CABLE Input. Выбери выход в разделе «Звук»"
	}
	os.Remove(marker)
	return next, "Выбран CABLE Input. Проверь CABLE Output в Dota 2"
}
