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
