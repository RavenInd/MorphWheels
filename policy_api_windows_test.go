package main

import (
	"strings"
	"testing"
)

func TestPolicyStringCopy(t *testing.T) {
	for _, value := range []string{"", testInterface, "Микрофон 🎙", strings.Repeat("A", 1024), strings.Repeat("B", 1025)} {
		h, hr := newPolicyString(value)
		if hr != 0 {
			t.Fatalf("WindowsCreateString: %#x", hr)
		}
		got, code := policyStringValue(h)
		if h != 0 {
			dropHString.Call(h)
		}
		if len(value) > 1024 {
			if code != policyUnsupported || got != "" {
				t.Fatal("oversized HSTRING accepted")
			}
		} else if code != 0 || got != value {
			t.Fatalf("bad HSTRING copy: %q, %#x", got, code)
		}
	}
}
