package main

import (
	"regexp"
	"strings"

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
