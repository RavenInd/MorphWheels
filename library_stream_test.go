package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"example.com/gachiduo/internal/audio"
)

func TestLibraryStreamingV1(t *testing.T) {
	l, err := defaults()
	if err != nil {
		t.Fatal(err)
	}
	l.Packs[0].Name = "🎧 <test> & \"hello\""
	l.Packs = append(l.Packs, Profile{Name: "empty", Wheels: []Ring{}}, Profile{Name: "nil"})
	b, e := json.Marshal(l)
	if e != nil {
		t.Fatal(e)
	}
	var out bytes.Buffer
	if e = writeLibraryJSON(&out, l); e != nil || !bytes.Equal(out.Bytes(), b) {
		t.Fatalf("not byte-compatible with v1: %v", e)
	}
	got, e := readLibraryJSON(bytes.NewReader(b), false)
	if e != nil || !reflect.DeepEqual(l, got) {
		t.Fatalf("lossy read: %v", e)
	}
	if _, e = readLibraryJSON(strings.NewReader(`{"unknown":[{}],"version":1,"Packs":null}`), false); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{`{}` + "{}", `{"Packs":[`, `{"Packs":42}`, `{"Packs":[{"Wheels":[{"Items":[` + strings.Repeat("{},", 10) + `{}]}]}]}`} {
		if _, e = readLibraryJSON(strings.NewReader(bad), false); e == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	w := newLibraryWriter(io.Discard)
	w.left = 1
	w.value("large")
	if !errors.Is(w.finish(), errLibrarySize) {
		t.Fatal("size limit ignored")
	}
	if !errors.Is(writeLibraryJSON(io.Discard, editorState(l)), errClip) {
		t.Fatal("reference persisted")
	}
}
func TestStreamingBackupAndFailure(t *testing.T) {
	file := filepath.Join(t.TempDir(), "library.json")
	l := studioFixture(t).current.Load().lib
	raw, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	for _, broken := range []bool{false, true} {
		if broken {
			if err = os.WriteFile(file, []byte(`{"Packs":[`), 0600); err != nil {
				t.Fatal(err)
			}
		}
		l.Revision++
		if err = saveLibrary(file, l); err != nil {
			t.Fatal(err)
		}
		if b, e := os.ReadFile(file + ".bak"); e != nil || !bytes.Equal(b, raw) {
			t.Fatal("good backup overwritten")
		}
	}
	l.Packs[0].Wheels[0].Items[0].Clip = &clipRef{}
	if !errors.Is(saveLibrary(file, l), errClip) {
		t.Fatal("invalid save succeeded")
	}
	if b, e := os.ReadFile(file + ".bak"); e != nil || !bytes.Equal(b, raw) {
		t.Fatal("backup changed after failed write")
	}
	if _, e := loadLibrary(file); e != nil {
		t.Fatal(e)
	}
}

func TestBackupRejectsUnusableLibrary(t *testing.T) {
	file := filepath.Join(t.TempDir(), "library.json")
	l := studioFixture(t).current.Load().lib
	l.Packs[1].Wheels = []Ring{{Name: "Voice", Kind: "sound", Items: []Entry{{Label: "GG", Sound: audio.Wave([]byte{1, 0})}}}}
	original, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err = backupLibrary(file); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"empty", "version", "duplicate", "bad WAV", "bad reference", "invalid device", "bad base64"} {
		t.Run(name, func(t *testing.T) {
			var bad Library
			if err := json.Unmarshal(original, &bad); err != nil {
				t.Fatal(err)
			}
			item := &bad.Packs[1].Wheels[0].Items[0]
			switch name {
			case "version":
				bad.Version = diskVersion + 1
			case "duplicate":
				bad.Packs[0].Name = bad.Packs[1].Name
			case "bad WAV":
				item.Sound[0] = 0
			case "bad reference":
				item.Clip = &clipRef{}
			case "invalid device":
				bad.Options.SessionMic = "invalid"
			}
			b, err := json.Marshal(bad)
			if err != nil {
				t.Fatal(err)
			}
			if name == "empty" {
				b = []byte("{}")
			}
			if name == "bad base64" {
				b = bytes.Replace(b, []byte(`"Sound":"`), []byte(`"Sound":"!`), 1)
			}
			if err = os.WriteFile(file, b, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = loadLibrary(file); err == nil {
				t.Fatal("fixture was loadable")
			}
			if err = saveLibrary(file, l); err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(file + ".bak"); err != nil || !bytes.Equal(got, original) {
				t.Fatal("unloadable library replaced backup")
			}
		})
	}
}
