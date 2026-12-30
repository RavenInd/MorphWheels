package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"example.com/gachiduo/internal/audio"
)

func TestEditorMedia(t *testing.T) {
	s := studioFixture(t)
	a, b, c := audio.Wave(bytes.Repeat([]byte{1, 0}, 48000)), audio.Wave(bytes.Repeat([]byte{2, 0}, 48000)), audio.Wave(bytes.Repeat([]byte{3, 0}, 48000))
	l := s.current.Load().lib
	l.Packs[1].Wheels = []Ring{{Name: "Audio", Kind: "sound", Key: "F6", Enabled: true, Items: []Entry{{Label: "One", Sound: a, Gain: 90}, {Label: "Two", Sound: b, Gain: 80}}}}
	v, err := compile(l)
	if err != nil {
		t.Fatal(err)
	}
	s.current.Store(v)
	post := func(path string, data any, want int) []byte {
		t.Helper()
		raw, e := json.Marshal(data)
		if e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest("POST", "http://"+s.host+path, bytes.NewReader(raw))
		if want != 403 {
			r.Header.Set("X-GachiDuo", s.token)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d, want %d: %.120s", path, w.Code, want, w.Body.String())
		}
		if path == "/clip" && want == 200 && w.Header().Get("Content-Type") != "audio/wav" {
			t.Fatal("invalid media type")
		}
		return w.Body.Bytes()
	}
	var state Library
	raw := post("/state", nil, 200)
	if len(raw) > 4096 || bytes.Contains(raw, []byte(`"Sound"`)) || json.Unmarshal(raw, &state) != nil {
		t.Fatal("embedded audio in editor state")
	}
	items := state.Packs[1].Wheels[0].Items
	if items[0].Clip == nil || *items[0].Clip != (clipRef{1, 0, 0, len(a)}) || !bytes.Equal(l.Packs[1].Wheels[0].Items[0].Sound, a) {
		t.Fatal("invalid reference or mutated live audio")
	}
	clip := func(rev int, ref *clipRef, status int) []byte {
		return post("/clip", map[string]any{"Revision": rev, "Clip": ref}, status)
	}
	clip(1, items[0].Clip, 403)
	clip(0, items[0].Clip, 400)
	if !bytes.Equal(clip(1, items[1].Clip, 200), b) {
		t.Fatal("wrong WAV")
	}
	for _, bad := range []*clipRef{nil, {-1, 0, 0, len(a)}, {0, 0, 0, len(a)}, {1, 1, 0, len(a)}, {1, 0, 2, len(a)}, {1, 0, 0, 45}} {
		clip(1, bad, 400)
	}
	post("/validate", state.Packs[1], 400)
	post("/save", state, 404)
	post("/save", l, 404)
	items[0].Sound = a
	post("/save-editor", state, 400)
	items[0].Sound = nil
	text := &state.Packs[0].Wheels[0].Items[0]
	text.Clip = items[0].Clip
	post("/save-editor", state, 400)
	text.Clip = nil
	// Reorder two equal-sized WAVs, remove a pack and add a new upload.
	state.Packs = state.Packs[1:]
	items[1].Gain = 32
	items[1].Label = "renamed"
	state.Packs[0].Wheels[0].Items = []Entry{items[1], {Label: "New", Gain: 75, Sound: c}, items[0]}
	var updated Library
	if e := json.Unmarshal(post("/save-editor", state, 200), &updated); e != nil || updated.Revision != 2 {
		t.Fatalf("revision %d: %v", updated.Revision, e)
	}
	post("/save-editor", state, 400)
	clip(1, items[0].Clip, 400)
	post("/pack-file", map[string]int{"Revision": 1}, 400)
	pack := post("/pack-file", map[string]int{"Revision": 2}, 200)
	var f struct {
		Version int
		Pack    Profile
	}
	if json.Unmarshal(pack, &f) != nil || f.Version != 1 || bytes.Contains(pack, []byte(`"Clip"`)) {
		t.Fatal("broken export")
	}
	post("/validate", f.Pack, 200)
	disk, e := loadLibrary(s.file)
	if e != nil {
		t.Fatal(e)
	}
	for i, expected := range [][]byte{b, c, a} {
		it := updated.Packs[0].Wheels[0].Items[i]
		if it.Sound != nil || !bytes.Equal(clip(2, it.Clip, 200), expected) || !bytes.Equal(f.Pack.Wheels[0].Items[i].Sound, expected) || !bytes.Equal(disk.wheels()[0].Items[i].Sound, expected) {
			t.Fatalf("wrong audio for item %d", i)
		}
	}
	if it := disk.wheels()[0].Items[0]; it.Gain != 32 || it.Label != "renamed" {
		t.Fatal("edit lost")
	}
}
