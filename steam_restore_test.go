package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func makeSteamProfile(t *testing.T, root, dir, id, body string, mode steamLaunchMode) (string, string) {
	t.Helper()
	file := filepath.Join(root, "userdata", id, "config", "localconfig.vdf")
	journal := steamRecord(dir, id)
	if err := writeAtomic(file, []byte(vdf(body))); err != nil {
		t.Fatal(err)
	}
	if err := applySteamMode(file, journal, id, mode, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	return file, journal
}
func checkSteamFile(t *testing.T, file, want string) {
	t.Helper()
	if b, err := os.ReadFile(file); err != nil || string(b) != want {
		t.Fatalf("%s: %v, got %s", file, err, b)
	}
}

func TestSteamRestoreAllProfiles(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	const first = `"LaunchOptions" "-console"`
	const third = `"LaunchOptions" "-novid -gamestateintegration"`
	a, _ := makeSteamProfile(t, root, dir, "123", first, steamBefore)
	b, record := makeSteamProfile(t, root, dir, "234", "", steamBasic)
	if err := os.Rename(record, record+".pending"); err != nil {
		t.Fatal(err)
	}
	c, _ := makeSteamProfile(t, root, dir, "345", third, steamBefore)
	// The logged-in account has its own options, no journal and no relation
	// to the other profiles. Do not infer ownership from the command text.
	other := filepath.Join(root, "userdata", "456", "config", "localconfig.vdf")
	untouched := vdf(`"LaunchOptions" "-gamestateintegration +exec gachiduo_voice_456.cfg"`)
	if err := writeAtomic(other, []byte(untouched)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"steam-0.json", "steam-01.json", "steam-4294967296.json", "steam-456.json.bak", "steam--456.json", "steam-456.json.pending.old", "steam-456.json.voice.tmp"} {
		if err := writeAtomic(filepath.Join(dir, name), []byte("{}")); err != nil {
			t.Fatal(err)
		}
	}
	ids, err := steamRemovalIDs(dir)
	if err != nil || !reflect.DeepEqual(ids, []string{"123", "234", "345"}) {
		t.Fatal(ids, err)
	}
	if err := restoreSteamProfiles(dir, []string{root}, ids, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	checkSteamFile(t, a, vdf(first))
	checkSteamFile(t, b, vdf(""))
	checkSteamFile(t, c, vdf(third))
	checkSteamFile(t, other, untouched)
	if remaining, err := steamRemovalIDs(dir); err != nil || len(remaining) != 0 {
		t.Fatal(remaining, err)
	}
}

func TestSteamRestoreKeepsManualEdits(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	a, r := makeSteamProfile(t, root, dir, "111", "", steamBefore)
	b, _ := makeSteamProfile(t, root, dir, "222", "", steamBasic)
	original, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(original), voiceExec("111"), voiceExec("111")+" -novid", 1)
	if err = writeAtomic(a, []byte(edited)); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(r)
	if err != nil {
		t.Fatal(err)
	}
	attempt := func() error {
		ids, e := steamRemovalIDs(dir)
		if e != nil {
			return e
		}
		return restoreSteamProfiles(dir, []string{root}, ids, func() bool { return true })
	}
	if err = attempt(); err == nil || !strings.Contains(err.Error(), "111") || strings.Contains(err.Error(), "222") {
		t.Fatal(err)
	}
	checkSteamFile(t, a, edited)
	checkSteamFile(t, r, string(before))
	checkSteamFile(t, b, vdf(""))
	// Retry restores the outstanding profile only. Unrelated new VDF data survives.
	if err = writeAtomic(a, bytes.Replace(original, []byte("1234"), []byte("9999"), 1)); err != nil {
		t.Fatal(err)
	}
	if err = attempt(); err != nil {
		t.Fatal(err)
	}
	checkSteamFile(t, a, strings.Replace(vdf(""), "1234", "9999", 1))
	if hasFlagRecord(r) {
		t.Fatal("journal still present")
	}
}

func TestSteamRestoreRefusesUnknownState(t *testing.T) {
	for _, kind := range []string{"missing", "duplicate", "linkDir", "linkFile", "linkRecord", "bad", "forged", "conflict", "live", "changed", "switch"} {
		t.Run(kind, func(t *testing.T) {
			root, dir := t.TempDir(), t.TempDir()
			file, record := makeSteamProfile(t, root, dir, "111", "", steamBefore)
			roots := []string{root}
			snapshot, e := os.ReadFile(file)
			if e != nil {
				t.Fatal(e)
			}
			link := func(path string) {
				if err := os.Rename(path, path+".real"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(path+".real", path); err != nil {
					t.Skip(err)
				}
			}
			calls := 0
			closed := func() bool {
				calls++
				if kind == "changed" && calls == 2 {
					snapshot = append(snapshot, '\n')
					if err := writeAtomic(file, snapshot); err != nil {
						t.Fatal(err)
					}
				}
				return kind != "live" && (kind != "switch" || calls < 3)
			}
			switch kind {
			case "missing":
				roots = []string{t.TempDir()}
			case "duplicate":
				other := t.TempDir()
				roots = append(roots, other)
				if err := writeAtomic(filepath.Join(other, "userdata", "111", "config", "localconfig.vdf"), snapshot); err != nil {
					t.Fatal(err)
				}
			case "linkDir":
				link(filepath.Dir(file))
			case "linkFile":
				link(file)
			case "linkRecord":
				link(record)
			case "bad":
				if err := writeAtomic(record, []byte("{}")); err != nil {
					t.Fatal(err)
				}
			case "forged":
				if err := writeAtomic(record, []byte(`{"Existed":true,"Before":"-malicious","After":"-gamestateintegration"}`)); err != nil {
					t.Fatal(err)
				}
			case "conflict":
				if err := writeAtomic(record+".pending", []byte(`{"After":"-console -gamestateintegration"}`)); err != nil {
					t.Fatal(err)
				}
			}
			if err := restoreSteamProfiles(dir, roots, []string{"111"}, closed); err == nil || !hasFlagRecord(record) {
				t.Fatal(kind, err)
			}
			checkSteamFile(t, file, string(snapshot))
		})
	}
}

func TestSteamRestoreRetryAfterWrite(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	file, record := makeSteamProfile(t, root, dir, "123", "", steamBasic)
	saved, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	if err = writeAtomic(record+".pending", saved); err != nil {
		t.Fatal(err)
	}
	ids, err := steamRemovalIDs(dir)
	if err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}
	// Simulate a crash after restoring the VDF but before retiring both records.
	if err = writeAtomic(file, []byte(vdf(""))); err != nil {
		t.Fatal(err)
	}
	if err = restoreSteamProfiles(dir, []string{root}, ids, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	if hasFlagRecord(record) {
		t.Fatal("duplicate journal")
	}
	checkSteamFile(t, file, vdf(""))
}
