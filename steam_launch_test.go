package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const legacy097 = `\"C:\\Users\\Семён Тест\\AppData\\Local\\GachiDuo\\0.9.7\\GachiDuo.exe\" -steam-dota %command% `

func TestSteamNativeLaunch(t *testing.T) {
	for _, body := range []string{"", `"LaunchOptions" "-console -novid"`, `"LaunchOptions" "-gamestateintegration -novid"`, `"LaunchOptions" "-language \"russian\""`} {
		dir := t.TempDir()
		path := filepath.Join(dir, "userdata", "123", "config", "localconfig.vdf")
		record := steamRecord(dir, "123")
		initial := vdf(body)
		if err := writeAtomic(path, []byte(initial)); err != nil {
			t.Fatal(err)
		}
		apply := func(mode steamLaunchMode) string {
			t.Helper()
			if e := applySteamMode(path, record, "123", mode, func() bool { return true }); e != nil {
				t.Fatal(e)
			}
			data, e := readSteam(path)
			if e != nil {
				t.Fatal(e)
			}
			return string(data)
		}
		from096 := apply(steamBasic)
		span, _ := launchSpan([]byte(from096))
		old := span.patch([]byte(from096), legacy097+from096[span.start:span.end], false)
		if e := writeAtomic(path, old); e != nil {
			t.Fatal(e)
		}
		native := apply(steamBefore)
		if strings.Contains(native, ".exe") || strings.Contains(native, "%command%") || strings.Contains(native, "-steam-dota") || strings.Count(native, gsiFlag) != 1 || strings.Count(native, "+exec gachiduo_voice_123.cfg") != 1 {
			t.Fatal(native)
		}
		if apply(steamBefore) != native || apply(steamBasic) != native {
			t.Fatal("duplicate launch option")
		}
		if plain := apply(steamDetach); plain != from096 {
			t.Fatal("changed other options", plain)
		}
		apply(steamBefore)
		if result := apply(steamUninstall); result != initial {
			t.Fatal("partial rollback", result)
		}
	}
}
func TestDirectRemovalKeepsArguments(t *testing.T) {
	data := []byte(vdf(`"LaunchOptions" "` + legacy097 + `-vulkan -novid +exec autoexec.cfg"`))
	out, err := planSteam(data, "333", steamBefore)
	if err != nil {
		t.Fatal(err)
	}
	opts, _ := launchOptions(out)
	if opts != "-vulkan -novid +exec autoexec.cfg -gamestateintegration +exec gachiduo_voice_333.cfg" {
		t.Fatal(opts)
	}
	span, _ := launchSpan(out)
	edited := span.patch(out, opts+" -language russian", false)
	if !hasVoiceExec(string(edited[span.start:span.end+len(" -language russian")]), "333") {
		t.Fatal("user options after CFG")
	}
	out, err = planSteam(edited, "333", steamDetach)
	opts, _ = launchOptions(out)
	if err != nil || opts != "-vulkan -novid +exec autoexec.cfg -gamestateintegration -language russian" {
		t.Fatal(err, opts)
	}
	for _, bad := range []string{"another.exe %command%", "unexpected -steam-dota %command%", "-novid +voice_device_override myUSB"} {
		if _, e := planSteam([]byte(vdf(`"LaunchOptions" "`+bad+`"`)), "123", steamBefore); e == nil {
			t.Fatal("conflict", bad)
		}
	}
	if _, e := planSteam(data, "../cfg", steamBefore); e == nil {
		t.Fatal("invalid profile")
	}
	path := filepath.Join(t.TempDir(), "vdf")
	_ = writeAtomic(path, data)
	count := 0
	if err := writeOptions(path, data, edited, func() bool { count++; return count == 1 }); err == nil {
		t.Fatal("Steam restarted")
	}
	result, _ := readSteam(path)
	if !bytes.Equal(result, data) {
		t.Fatal("edited live VDF")
	}
}

func TestTransientMic(t *testing.T) {
	for _, end := range []string{"no-write", "saved", "user"} {
		before := `"voice_device_override" "Mic A"`
		dir, file, record := voiceFixture(t, before)
		v, e := findVoice(dir)
		if e != nil {
			t.Fatal(e)
		}
		cfg := filepath.Join(t.TempDir(), voiceFilename("123"))
		r := routeDetails(v, voiceBackup{After: exampleCable, Repeat: true, Mic: "usb", Team: "MOUSE4"})
		ok := func() bool { return true }
		if publishVoiceCFG(v, record, cfg, r, ok) == nil {
			t.Fatal("missing approval")
		}
		b, _ := json.Marshal(r)
		if e := writeAtomic(record+".auto", b); e != nil {
			t.Fatal(e)
		}
		if e := publishVoiceCFG(v, record, cfg, r, ok); e != nil {
			t.Fatal(e)
		}
		if b, _ := os.ReadFile(file); string(b) != before {
			t.Fatal("edited VCFG while playing")
		}
		stage := voiceStage{record, cfg}
		if _, err := os.Stat(record); !os.IsNotExist(err) {
			t.Fatal("idle stage became live")
		}
		if !stage.ready(r) {
			t.Fatal("not ready before launch")
		}
		// Simulate a game reading the command before the watcher observes its PID.
		earliest, _ := os.ReadFile(cfg)
		want, _ := voiceCFG(r.After)
		if !bytes.Equal(earliest, want) {
			t.Fatal("late CFG")
		}
		if err := stage.activate(ok); err != nil {
			t.Fatal(err)
		}
		if err := stage.activate(ok); err != nil {
			t.Fatal("duplicate activation", err)
		}
		stored, e := loadVoiceBackup(record)
		if e != nil || !stored.Temporary || !matchesVoice(v, stored) {
			t.Fatal("manual PTT unavailable", e)
		}
		expected, e := voiceCFG(exampleCable)
		if e != nil {
			t.Fatal(e)
		}
		if b, _ := os.ReadFile(cfg); !bytes.Equal(b, expected) {
			t.Fatal("missing temporary cfg")
		}
		if e := cleanupVoiceCFG(cfg, expected); e != nil {
			t.Fatal(e)
		}
		if _, e := os.Stat(cfg); !os.IsNotExist(e) {
			t.Fatal("stale CFG")
		}
		if end == "saved" {
			_ = writeAtomic(file, v.replace(r.After))
		}
		if end == "user" {
			_ = writeAtomic(file, v.replace("Mic B"))
			before = `"voice_device_override" "Mic B"`
		}
		if e := (voiceSession{dir, "123", record}).restore(ok); e != nil {
			t.Fatal(e)
		}
		if b, _ := os.ReadFile(file); string(b) != before {
			t.Fatal(string(b))
		}
		if repeatApproved(record, r) != (end != "user") {
			t.Fatal("invalid future approval")
		}
	}
}
func TestTransientGuards(t *testing.T) {
	for _, bad := range []string{"CABLE Output VB-Audio;quit", "CABLE Output VB-Audio\nquit", "CABLE Output VB-Audio\"", "other"} {
		if _, err := voiceCFG(bad); err == nil {
			t.Fatal("bad command accepted")
		}
	}
	f := filepath.Join(t.TempDir(), "mine.cfg")
	_ = writeAtomic(f, []byte("custom"))
	if cleanupVoiceCFG(f, []byte("owned")) == nil {
		t.Fatal("deleted third party config")
	}
	if b, _ := os.ReadFile(f); string(b) != "custom" {
		t.Fatal("foreign config lost")
	}
}
