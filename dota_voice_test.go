package main

import (
	"bytes"
	"example.com/gachiduo/internal/audio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const exampleCable = "CABLE Output (VB-Audio Virtual Cable)"

func voiceFixture(t *testing.T, content string) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	f := filepath.Join(dir, "machine_convars.vcfg")
	if e := os.WriteFile(f, []byte(content), 0600); e != nil {
		t.Fatal(e)
	}
	return dir, f, backupFile(t.TempDir(), "123")
}
func TestVoiceConfigRoundTrip(t *testing.T) {
	for _, old := range []string{"", "  \"voice_device_override\" \"#OS_Default_Device\" // existing\r\n", "  \"voice_device_override\" \"USB Mic\"\r\n"} {
		src := "\xef\xbb\xbf\"config\"\r\n{\r\n \"convars\"\r\n {\r\n  \"sound_device_override\" \"{xyz}\"\r\n" + old + "  \"volume\" \"0.5\"\r\n }\r\n}\r\n"
		dir, path, bak := voiceFixture(t, src)
		v, e := findVoice(dir)
		if e != nil {
			t.Fatal(e)
		}
		allow := func() bool { return true }
		if e = applyVoice(v, bak, voiceBackup{After: exampleCable}, allow); e != nil {
			t.Fatal(e)
		}
		orig, e := os.ReadFile(bak + ".original")
		if e != nil || string(orig) != src {
			t.Fatal("backup")
		}
		current, _ := os.ReadFile(path)
		if !bytes.Contains(current, []byte(exampleCable)) {
			t.Fatal("device missing")
		}
		if e = os.WriteFile(path, bytes.ReplaceAll(current, []byte("0.5"), []byte("0.8")), 0600); e != nil {
			t.Fatal(e)
		}
		v, e = findVoice(dir)
		if e != nil {
			t.Fatal(e)
		}
		if e = restoreVoice(v, bak, allow); e != nil {
			t.Fatal(e)
		}
		got, _ := os.ReadFile(path)
		if string(got) != strings.ReplaceAll(src, "0.5", "0.8") {
			t.Fatalf("restore clobbered other settings %q", got)
		}
	}
}
func TestRejectUnsafeVoiceEdit(t *testing.T) {
	for _, src := range []string{`"config" {`, `"voice_device_override" "A" "voice_device_override" "B"`, `"voice_device_override" "A; B"`, `"volume" "0.6"`} {
		d, _, _ := voiceFixture(t, src)
		if _, e := findVoice(d); e == nil {
			t.Fatal(src)
		}
	}
	src := `"voice_device_override" "physical"`
	d, f, b := voiceFixture(t, src)
	v, e := findVoice(d)
	if e != nil {
		t.Fatal(e)
	}
	r := voiceBackup{After: exampleCable}
	if e = applyVoice(v, b, r, func() bool { return false }); e == nil {
		t.Fatal("guard")
	}
	if got, _ := os.ReadFile(f); string(got) != src {
		t.Fatal("guard changed file")
	}
	allow := func() bool { return true }
	if e = applyVoice(v, b, r, allow); e != nil {
		t.Fatal(e)
	}
	os.WriteFile(f, []byte(`"voice_device_override" "new setting"`), 0600)
	v, _ = findVoice(d)
	if e = restoreVoice(v, b, allow); e == nil {
		t.Fatal("overwrote manual change")
	}
	os.WriteFile(filepath.Join(d, "user_convars_0_slot0.vcfg"), []byte(src), 0600)
	if _, e = findVoice(d); e == nil {
		t.Fatal("multiple matches")
	}
}
func TestVerifyCablePairAndPTT(t *testing.T) {
	ds := []audio.Endpoint{{ID: "out", Name: "CABLE Input (VB-Audio Virtual Cable)"}, {ID: "in", Name: exampleCable, Input: true}}
	if _, e := cableMic(ds, "speakers"); e == nil {
		t.Fatal("not routed")
	}
	d, e := cableMic(ds, "out")
	if e != nil || d.ID != "in" {
		t.Fatal(e)
	}
	if _, e = cableMic(append(ds, ds[1]), "out"); e == nil {
		t.Fatal("duplicate")
	}
	r := &voiceBackup{Mic: "usb", Output: "out", Team: "MOUSE4"}
	if !manualAllowed(r, "out", "MOUSE4", "MOUSE4", "") || manualAllowed(r, "out", "MOUSE4", "MOUSE5", "") || manualAllowed(r, "speakers", "MOUSE4", "MOUSE4", "") || manualAllowed(r, "out", "MOUSE5", "MOUSE4", "MOUSE5") {
		t.Fatal("mismatched mic consent")
	}
}
