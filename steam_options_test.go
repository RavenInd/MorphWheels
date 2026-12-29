package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func vdf(body string) string {
	return "\xef\xbb\xbf" + `"UserLocalConfigStore"
{
 // not Dota
 "Software" { "valve" { "STEAM" { "Apps" {
 "730" { "LaunchOptions" "-novid" }
 "570" { "LastPlayed" "1234" ` + body + ` "cloud" {"value" "hello}{"} }
 } } } }
 "unrelated" { "LaunchOptions" "kept" }
}
`
}
func TestLaunchOptionsPreserve(t *testing.T) {
	for _, src := range []string{`"LaunchOptions" "-novid -language russian"`, `"LAUNCHOPTIONS" ""`, `"launchoptions" "-console +say \"two words\" -something-gamestateintegration"`, `"launchoptions" "+say \"hi -gamestateintegration here\""`, ""} {
		dir := t.TempDir()
		path := filepath.Join(dir, "localconfig.vdf")
		record := steamRecord(dir, "456")
		before := strings.ReplaceAll(vdf(src), "\n", "\r\n")
		if e := os.WriteFile(path, []byte(before), 0600); e != nil {
			t.Fatal(e)
		}
		closed := func() bool { return true }
		if e := updateFlag(path, record, false, closed); e != nil {
			t.Fatal(src, e)
		}
		first, _ := os.ReadFile(path)
		if !strings.Contains(string(first), `"730" { "LaunchOptions" "-novid" }`) || strings.Count(string(first), gsiFlag) != 1+strings.Count(before, gsiFlag) {
			t.Fatal("changed unrelated app or missed flag", string(first))
		}
		if e := updateFlag(path, record, false, closed); e != nil {
			t.Fatal(e)
		}
		again, _ := os.ReadFile(path)
		if string(first) != string(again) {
			t.Fatal("duplicate flag")
		}
		if e := updateFlag(path, record, true, closed); e != nil {
			t.Fatal(e)
		}
		result, _ := os.ReadFile(path)
		if string(result) != before {
			t.Fatal("roundtrip", string(result))
		}
		if src == "" && strings.Count(string(result), "LaunchOptions") != 2 {
			t.Fatal("stale entry")
		}
	}
}
func TestLaunchOptionsGuards(t *testing.T) {
	for _, input := range []string{
		vdf(`"LaunchOptions" "one" "LaunchOptions" "two"`), vdf(`"LaunchOptions" "%command%"`), vdf(`"LaunchOptions" "broken`),
		vdf("") + "}", strings.Replace(vdf(""), `"570"`, `"700"`, 1), strings.Replace(vdf(""), `"570"`, `"570" {} "570"`, 1),
	} {
		if _, _, e := planFlag([]byte(input)); e == nil {
			t.Fatal("ambiguous write", input)
		}
	}
	for _, flag := range []string{"-gamestateintegration", "-NoVid -GAMESTATEINTEGRATION", `\"-gamestateintegration\"`} {
		b := vdf(`"LaunchOptions" "` + flag + `"`)
		out, ch, e := planFlag([]byte(b))
		if e != nil || string(out) != b || ch.After != "" {
			t.Fatal("existing", e)
		}
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "localconfig.vdf")
	record := steamRecord(dir, "123")
	write := func(v string) {
		if e := os.WriteFile(file, []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
	}
	b := vdf(`"LaunchOptions" "-novid"`)
	write(b)
	count := 0
	if updateFlag(file, record, false, func() bool { count++; return count == 1 }) == nil {
		t.Fatal("Steam came back")
	}
	if _, e := os.Stat(record); !os.IsNotExist(e) {
		t.Fatal("uncommitted ownership record")
	}
	if left, _ := os.ReadFile(file); string(left) != b {
		t.Fatal("edited live file")
	}
	closed := func() bool { return true }
	if e := updateFlag(file, record, false, closed); e != nil {
		t.Fatal(e)
	}
	changed := vdf(`"LaunchOptions" "-novid -gamestateintegration -new"`)
	write(changed)
	if updateFlag(file, record, true, closed) == nil {
		t.Fatal("overwrote user edits")
	}
	if left, _ := os.ReadFile(file); string(left) != changed {
		t.Fatal("lost user changes")
	}
}

func TestSteamInterruptedWrite(t *testing.T) {
	for _, mode := range []string{"before", "after", "edited", "bad"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			path, record := filepath.Join(dir, "localconfig.vdf"), steamRecord(dir, "456")
			closed := func() bool { return true }
			original := vdf("")
			write := func(file, value string) {
				if e := os.WriteFile(file, []byte(value), 0600); e != nil {
					t.Fatal(e)
				}
			}
			write(path, original)
			if e := updateFlag(path, record, false, closed); e != nil {
				t.Fatal(e)
			}
			if e := os.Rename(record, record+".pending"); e != nil {
				t.Fatal(e)
			}
			if mode == "before" {
				write(path, original)
			}
			if mode == "edited" {
				write(path, vdf(`"LaunchOptions" "-console"`))
			}
			if mode == "bad" {
				write(record+".pending", "{}")
			}
			snapshot, _ := os.ReadFile(path)
			e := applySteamMode(path, record, "456", steamUninstall, closed)
			after, _ := os.ReadFile(path)
			if mode == "edited" || mode == "bad" {
				if e == nil || string(snapshot) != string(after) || !hasFlagRecord(record) {
					t.Fatal("changed external settings or discarded evidence")
				}
			} else if e != nil || hasFlagRecord(record) || string(after) != original {
				t.Fatal("recovery", e, string(after))
			}
		})
	}
}
