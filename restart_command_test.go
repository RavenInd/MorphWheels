package main

import (
	"example.com/gachiduo/internal/audio"
	"testing"
)

func TestRestartText(t *testing.T) {
	d := audio.Endpoint{ID: "a", Name: "Микрофон (USB 音声 23)", Input: true}
	if text := restartText(d, []audio.Endpoint{d, {ID: "b", Name: d.Name}}); text != `voice_device_override "Микрофон (USB 音声 23)"` {
		t.Fatal(text)
	}
	for _, list := range [][]audio.Endpoint{nil, {d, d}, {{ID: "b", Name: d.Name, Input: true}}, {d, {ID: "b", Name: "микрофон (USB 音声 23)", Input: true}}} {
		if restartText(d, list) != "" {
			t.Fatal(list)
		}
	}
	for _, s := range []string{"", "a\"", "a;quit", "a\nquit", "/x", "\\x", "x\u202e", " mic", "#default", "m$", "m`"} {
		d.Name = s
		if restartText(d, []audio.Endpoint{d}) != "" {
			t.Fatal(s)
		}
	}
}
