package dotakeys

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const profile = `"KeyBindings" {
 "Name" "CUSTOM"
 "Keys" {
  // test data, not a player's profile
  "ChatVoice" { "Action" "+voicerecord" "Key" "B" }
  "ChatVoiceParty" { "Name" "ChatVoiceParty" "Key" "mouse5" "Action" "+iv_voicerecord_party" }
  "ChatVoiceTeam" { "Name" "ChatVoiceTeam" "Action" "+voicerecord" "Key" "MOUSE4" }
  ChatTeam { Action say Key ENTER }
  ChatGlobal { Dependency ChatTeam DependencyText "SHIFT-" }
  ChatTeam2 { Key KP_ENTER }
  ChatGlobal2 { Key KP_ENTER Modifier SHIFT }
  ScanCamera { Key F10 }
  Skip { Key "\" }
 }
}`

func TestSavedBindings(t *testing.T) {
	k, e := Parse([]byte("\ufeff" + strings.ReplaceAll(profile, "\n", "\r\n")))
	if e != nil || k.TeamPTT != "MOUSE4" || k.PartyPTT != "MOUSE5" || k.TeamChat != "ENTER" || k.AllChat != "SHIFT+ENTER" || len(k.Conflicts) != 1 {
		t.Fatal(k, e)
	}
	var b bytes.Buffer
	Report(&b, k, nil)
	if !strings.Contains(b.String(), "[PTT TEAM]  MOUSE4") || !strings.Contains(k.Hint("voice"), "MOUSE4") {
		t.Fatal(b.String())
	}
}
func TestVoice(t *testing.T) {
	for _, c := range []struct{ data, team, party string }{
		{`ChatVoiceTeam{ Key mouse5 } ChatVoiceParty{Key mouse4}`, "MOUSE5", "MOUSE4"},
		{`ChatVoice{Key mouse4} ChatVoiceTeam{Action "+voicerecord"}`, "", ""},
		{`ChatVoice{Key mouse4}`, "MOUSE4", ""},
		{`Bind{Action "+iv_voicerecord_party" Key mouse5}`, "", "MOUSE5"},
		{`Binding{Action "+voicerecord" Key "v"} Other{Action "+voicerecord_party" Key p}`, "V", "P"},
		{`ChatVoiceTeam{Key MOUSE4} ChatVoiceTeam{Key MOUSE5}`, "", ""},
		{`ChatVoiceTeam{Key MOUSE4 Modifier Alt}`, "ALT+MOUSE4", ""},
		{`ChatVoiceTeam{Key "MOUSE5" Modifier "0"}`, "MOUSE5", ""},
		{`ChatVoiceTeam{Key "NONE"}`, "", ""},
	} {
		got, e := Parse([]byte(c.data))
		if e != nil || got.TeamPTT != c.team || got.PartyPTT != c.party {
			t.Fatal(c, got, e)
		}
	}
}
func TestMalformed(t *testing.T) {
	for _, input := range []string{"", "not a config", "open { Key V", "X { Key \"V }", "X { Key V } }", strings.Repeat("a {", 60) + strings.Repeat("}", 60), "X { Key \x00 }", strings.Repeat(" ", maxBytes+1)} {
		if _, err := Parse([]byte(input)); err == nil {
			t.Fatal("accepted invalid input")
		}
	}
}
func TestAccounts(t *testing.T) {
	root := t.TempDir()
	makeConfig := func(user string) string {
		path := filepath.Join(root, "userdata", user, "570", "remote", "cfg", FileName)
		if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(path, []byte(profile), 0600); e != nil {
			t.Fatal(e)
		}
		return path
	}
	roots := []string{root, root}
	makeConfig("0")
	makeConfig("unrelated")
	if _, e := locate(roots, ""); e != missing {
		t.Fatal(e)
	}
	p := makeConfig("123")
	if got, e := locate(roots, ""); got != p || e != nil {
		t.Fatal(got, e)
	}
	if _, e := locate(roots, "999"); e != missing {
		t.Fatal("unexpected fallback", e)
	}
	q := makeConfig("321")
	if _, e := locate(roots, ""); e != ambiguous {
		t.Fatal(e)
	}
	if got, e := locate(roots, "321"); e != nil || got != q {
		t.Fatal(got, e)
	}
	if k, e := Detect(q); e != nil || k.TeamPTT != "MOUSE4" {
		t.Fatal(k, e)
	}
	raw, _ := os.ReadFile(q)
	if string(raw) != profile {
		t.Fatal("file changed")
	}
}
