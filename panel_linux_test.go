package main

import (
	"strings"
	"testing"
)

func TestPanelLoopbackOnly(t *testing.T) {
	base := "http://127.0.0.1:47381/#"
	valid := base + strings.Repeat("e", 48)
	if !panelURL.MatchString(valid) {
		t.Fatal("bad address")
	}
	for _, v := range []string{valid + "x", valid + "\n", base, strings.Replace(valid, "127.0.0.1", "localhost", 1), strings.Replace(valid, "47381", "80", 1), strings.Replace(valid, "127.0.0.1", "127.0.0.1@invalid", 1)} {
		if panelURL.MatchString(v) {
			t.Fatal("accepted external or malformed address")
		}
	}
}
