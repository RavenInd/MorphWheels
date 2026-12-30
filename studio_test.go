package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"example.com/gachiduo/internal/dotakeys"
	"example.com/gachiduo/internal/wheel"
)

func studioFixture(t *testing.T) *Studio {
	t.Helper()
	s := &Studio{file: filepath.Join(t.TempDir(), "library.json"), host: "127.0.0.1:47381", token: "secret", ctx: t.Context()}
	s.bindings.Store(&dotakeys.Keys{TeamPTT: "MOUSE4", PartyPTT: "MOUSE5", TeamChat: "ENTER", AllChat: "SHIFT+ENTER"})
	p := Profile{Name: "Тест", Wheels: []Ring{{Name: "Карта", Kind: "team", Enabled: true, Key: "CTRL+F6", Random: "MOUSE5", Items: []Entry{{Text: "Top"}, {Text: "Bottom"}}}}}
	l := Library{Version: 1, Revision: 1, Packs: []Profile{p, {Name: "Другой"}}, Options: Preferences{TextMode: "copy", Volume: 80}}
	x, e := compile(l)
	if e != nil {
		t.Fatal(e)
	}
	s.current.Store(x)
	return s
}
func TestStudioProfiles(t *testing.T) {
	l, e := defaults()
	if e != nil {
		t.Fatal(e)
	}
	for i, p := range l.Packs {
		l.Active = i
		v, e := compile(l)
		if e != nil {
			t.Fatal(e)
		}
		expected := 3
		if i >= 2 {
			expected = 4
		}
		if len(p.Wheels) != expected || len(v.shortcuts) != expected+2 || len(p.Wheels[1].Items) != 10 {
			t.Fatal("incomplete preset")
		}
	}
	p := l.Packs[0]
	p.Wheels[0].Random = p.Wheels[1].Key
	if _, e := validProfile(p); e == nil {
		t.Fatal("duplicate shortcut")
	}
	p.Wheels[0].Random = ""
	p.Wheels[1].Items[0].Sound = []byte("bad")
	if _, e := validProfile(p); e == nil {
		t.Fatal("invalid sound accepted")
	}
}
func TestStudioHTTPAndBackup(t *testing.T) {
	s := studioFixture(t)
	req := func(path, token, origin string, data any, want int) {
		t.Helper()
		b, e := json.Marshal(data)
		if e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest("POST", "http://"+s.host+path, bytes.NewReader(b))
		r.Header.Set("X-GachiDuo", token)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
	l := s.current.Load().lib
	req("/state", "", "", nil, 403)
	req("/state", s.token, "https://other.example", nil, 403)
	req("/state", s.token, "http://"+s.host, nil, 200)
	req("/save-editor", s.token, "", map[string]int{"unknown": 1}, 400)
	req("/save-editor", s.token, "", l, 200)
	req("/save-editor", s.token, "", l, 400)
	l = s.current.Load().lib
	l.Active = 1
	l.Options.VoiceKey = "MOUSE5"
	req("/save-editor", s.token, "", l, 200)
	x, e := loadLibrary(s.file)
	if e != nil || x.lib.Active != 1 || x.lib.Revision != 3 || s.effective(x.lib.Options).TeamPTT != "MOUSE5" {
		t.Fatalf("load: %v", e)
	}
	b, e := loadLibrary(s.file + ".bak")
	if e != nil || b.lib.Active != 0 || b.lib.Revision != 2 {
		t.Fatalf("backup: %v", e)
	}
}
func TestStudioGestureSafety(t *testing.T) {
	s := studioFixture(t)
	a := &app{live: live{st: s}, overlay: true, done: make(chan result, 16)}
	a.syncLibrary()
	var sent []string
	a.deliver = func(k wheel.Key, msg, key string) error {
		if k != wheel.Team || key != "ENTER" {
			t.Errorf("unexpected chat: %d %s", k, key)
		}
		sent = append(sent, msg)
		return nil
	}
	center, top := wheel.Point{}, wheel.Point{Y: -210}
	hot := "CTRL+F6"
	start := func() {
		t.Helper()
		if !a.begin(hot, center) || a.g.Active != wheel.Team {
			t.Fatal("not active")
		}
		a.move(top)
	}
	start()
	a.finish(hot, center, true)
	start()
	a.finish(hot, top, false)
	start()
	a.abort()
	a.finish(hot, top, true)
	a.g = wheel.Gesture{}
	a.g.Down(wheel.Team, 2, 640, center, time.Now().Add(-wheel.Timeout), true)
	a.trigger = hot
	a.move(top)
	if a.trigger != "" || len(sent) != 0 {
		t.Fatal("failed cancellation")
	}
	start()
	a.finish(hot, top, true)
	a.finish(hot, top, true)
	if len(sent) != 1 || sent[0] != "Top" {
		t.Fatal(sent)
	}
	a.begin("MOUSE5", center)
	a.finish("MOUSE5", center, true)
	if len(sent) != 2 || sent[1] != "Bottom" {
		t.Fatal(sent)
	}
	start()
	l := s.current.Load().lib
	l.Active = 1
	if e := s.store(l); e != nil {
		t.Fatal(e)
	}
	a.finish(hot, top, true)
	a.syncLibrary()
	if len(sent) != 2 || a.begin(hot, center) {
		t.Fatal("stale action")
	}
}
func TestReleaseVoiceOnPauseAndCompletion(t *testing.T) {
	a := &app{live: live{st: studioFixture(t)}, done: make(chan result, 2)}
	a.syncLibrary()
	calls := 0
	for i := 1; i <= 2; i++ {
		a.cancel = func() {}
		a.release = func() error { calls++; return nil }
		a.st.playing.Store(true)
		if i == 1 {
			a.done <- result{a.serial, nil}
			a.poll()
		} else {
			a.st.pause(true)
			a.syncLibrary()
		}
		a.stop()
		if calls != i || a.st.playing.Load() {
			t.Fatal("must release exactly once")
		}
	}
}

func TestEditorRequestLimits(t *testing.T) {
	s := studioFixture(t)
	initial := s.current.Load()
	request := func(path, body, header, value string, status int) string {
		t.Helper()
		req := httptest.NewRequest("POST", "http://"+s.host+path, strings.NewReader(body))
		req.Header.Set("X-GachiDuo", s.token)
		req.Header.Set("Origin", "http://"+s.host)
		if header != "" {
			req.Header.Add(header, value)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != status || s.current.Load() != initial {
			t.Fatalf("%s: %d %.120s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	request("/state", "", "Origin", "https://other.example", 403)
	request("/state", "", "X-GachiDuo", s.token, 403)
	request("/state", "", "X-GachiDuo", "other", 403)
	if got := request("/direct-status", strings.Repeat(" ", 65536)+"{}", "", "", 400); !strings.Contains(got, "request body too large") {
		t.Fatal(got)
	}
	data, err := json.Marshal(initial.lib)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"Revision":1`, `"extra":false`, `"packs":[]`} {
		request("/save-editor", "{"+field+","+string(data[1:]), "", "", 400)
	}
	request("/save-editor", string(data)+"{}", "", "", 400)
	request("/save-editor", strings.Replace(string(data), `"Text":`, `"Oops":1,"Text":`, 1), "", "", 400)
	request("/save-editor", strings.Replace(string(data), `"Kind":`, `"kind":"team","Kind":`, 1), "", "", 400)
	request("/validate", strings.Repeat(" ", 65536)+`{"Name":"OK","Wheels":[]}`, "", "", 200)
	request("/validate", `{"Name":"OK","Wheels":[],"unknown":1}`, "", "", 400)
	request("/validate", `{"Name":"OK","Wheels":[]}[]`, "", "", 400)
	for _, input := range []string{
		`{"Packs":[` + strings.Repeat("{},", maxProfiles),
		`{"Packs":[{"Wheels":[` + strings.Repeat("{},", 32),
		`{"Packs":[{"Wheels":[{"Items":[` + strings.Repeat("{},", 10),
	} {
		if got := request("/save-editor", input+"{}", "", "", 400); !strings.Contains(got, "Превышен лимит") {
			t.Fatal(got)
		}
	}
}
