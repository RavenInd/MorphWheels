package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func diskCopy(t *testing.T, file string) Library {
	t.Helper()
	f, e := os.Open(file)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	l, e := readLibraryJSON(f, false)
	if e != nil {
		t.Fatal(e)
	}
	return l
}
func loadTestLibrary(t *testing.T, file string) *session {
	t.Helper()
	s, e := loadLibrary(file)
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func cycleLibrary(t *testing.T, file string, remove bool) {
	t.Helper()
	if e := serviceLibrary(file, remove); e != nil {
		t.Fatal(e)
	}
}

func TestBuild27Lifecycle(t *testing.T) {
	file := filepath.Join(t.TempDir(), "library.json")
	var l Library
	if src := os.Getenv("MW_LIBRARY_27"); src != "" {
		l = loadTestLibrary(t, src).lib
	} else {
		var e error
		l, e = defaults()
		if e != nil {
			t.Fatal(e)
		}
		for i := range l.Packs {
			l.Packs[i].StockID = ""
		}
		l.StockVersion = 1
	}
	l.Revision = 40
	l.Options.Volume = 34
	l.Packs[0].Wheels[0].Key = "F6"
	l.Packs[0].Wheels[1].Items[0].Gain = 42
	l.Packs[1].Wheels[1].Items[0].Label = "Мой крип"
	custom := l.Packs[1]
	copyPack := l.Packs[2]
	copyPack.Name = "Мой импорт"
	l.Packs = append(l.Packs, copyPack)
	l.Active = len(l.Packs) - 1
	backup := l
	backup.Packs = slices.Clone(backup.Packs)
	backup.Packs[l.Active].Name = "Только в резервной копии"
	if err := saveLibrary(file+".bak", backup); err != nil {
		t.Fatal(err)
	}
	if err := saveLibrary(file, l); err != nil {
		t.Fatal(err)
	}
	l.Options.Autostart = !l.Options.Autostart
	if err := persistLibrary(file, l, false); err != nil {
		t.Fatal(err)
	}
	cycleLibrary(t, file, false)
	disk := diskCopy(t, file)
	if disk.Version != diskVersion || len(disk.Stock) != 3 || len(disk.Packs) != 2 || !reflect.DeepEqual(disk.Packs, []Profile{custom, copyPack}) {
		t.Fatal("wrong on-disk ownership")
	}
	for n := 0; n < 2; n++ {
		s := loadTestLibrary(t, file)
		if len(s.lib.Packs) != 5 || s.lib.Active != 3 || s.lib.Options.Volume != 34 || s.lib.Packs[0].Wheels[0].Key != "F6" || s.lib.Packs[0].Wheels[1].Items[0].Gain != 42 || s.lib.Packs[4].Name != "Кор · Стандарт" {
			t.Fatal("upgrade lost preferences or duplicated a pack")
		}
		cycleLibrary(t, file, false)
	}
	for n := 0; n < 2; n++ {
		cycleLibrary(t, file, true)
		d := diskCopy(t, file)
		if d.Active != 1 || len(d.Stock) != 0 || d.StockVersion != 0 || !reflect.DeepEqual(d.Packs, []Profile{custom, copyPack}) {
			t.Fatal("personal content changed")
		}
		b := diskCopy(t, file+".bak")
		if len(b.Packs) != 2 || b.Packs[1].Name != "Только в резервной копии" || len(b.Stock) > 0 {
			t.Fatal("backup loss")
		}
	}
	cycleLibrary(t, file, false)
	re := loadTestLibrary(t, file).lib
	if len(re.Packs) != 5 || re.Active != 1 || !reflect.DeepEqual(re.Packs[:2], []Profile{custom, copyPack}) || re.Packs[3].Name != "Кор · Стандарт" {
		t.Fatal("reinstall")
	}
}

func TestPepperAndPersonal(t *testing.T) {
	s := studioFixture(t)
	l, e := defaults()
	if e != nil {
		t.Fatal(e)
	}
	l.Packs = append(l.Packs, Profile{Name: "Чёрный Мастер"})
	old, e := compile(l)
	if e != nil {
		t.Fatal(e)
	}
	s.current.Store(old)
	flip := func(on bool) {
		t.Helper()
		before := s.current.Load().lib
		o := before.Options
		o.Pepper = on
		if _, e := s.setStockOptions(before.Revision-1, o); !errors.Is(e, errRevision) {
			t.Fatal("stale toggle")
		}
		if _, e := s.setStockOptions(before.Revision, o); e != nil {
			t.Fatal(e)
		}
		got := loadTestLibrary(t, s.file)
		if !reflect.DeepEqual(got.lib, s.current.Load().lib) {
			t.Fatal("mismatch after restart")
		}
		s.current.Store(got)
	}
	flip(true)
	v := s.current.Load().lib
	if len(v.Packs) != 6 || v.Packs[4].Name != "Чёрный Мастер · Стандарт" || v.Packs[5].Name != "Белый Мастер" {
		t.Fatal("name collision")
	}
	v.Active = 4
	state := editorState(v)
	state.Packs[4].Wheels[0].Key = "F5"
	state.Packs[4].Wheels[1].Items[2].Gain = 31
	if e := resolveEditor(&state, v); e != nil {
		t.Fatal(e)
	}
	if e := s.store(state); e != nil {
		t.Fatal(e)
	}
	if _, ok := s.current.Load().shortcuts["F5"]; !ok {
		t.Fatal("missing binding")
	}
	flip(false)
	if _, ok := s.current.Load().shortcuts["F5"]; ok || s.current.Load().lib.Active != 0 || len(s.current.Load().lib.Packs) != 4 {
		t.Fatal("hidden binding active")
	}
	if _, e := s.restoreStock(s.current.Load().lib.Revision); e != nil || len(s.current.Load().lib.Packs) != 4 {
		t.Fatal("restore revealed hidden profiles")
	}
	flip(true)
	v = s.current.Load().lib
	if v.Packs[4].Wheels[0].Key != "F5" || v.Packs[4].Wheels[1].Items[2].Gain != 31 {
		t.Fatal("bindings reset")
	}
	var export bytes.Buffer
	if e = writePack(&export, v.Packs[5]); e != nil || bytes.Contains(export.Bytes(), []byte("StockID")) {
		t.Fatal("portable file leaked ownership")
	}
	var data struct{ Pack Profile }
	if e = json.Unmarshal(export.Bytes(), &data); e != nil {
		t.Fatal(e)
	}
	before := editorState(v)
	before.Packs[4].Wheels[0].Items[0].Text = "Моя шутка"
	data.Pack.Name = "Моя копия"
	before.Packs = append(before.Packs, data.Pack)
	if e := resolveEditor(&before, v); e != nil {
		t.Fatal(e)
	}
	if before.Packs[4].StockID != "" || before.Packs[6].StockID != "" {
		t.Fatal("edit or import still marked built-in")
	}
	if e = s.store(before); e != nil {
		t.Fatal(e)
	}
	flip(false)
	cycleLibrary(t, s.file, true)
	disk := diskCopy(t, s.file)
	if len(disk.Packs) != 3 || disk.Packs[1].Wheels[0].Items[0].Text != "Моя шутка" || !reflect.DeepEqual(disk.Packs[2], data.Pack) || len(disk.Stock) != 0 {
		t.Fatal("lost a personal copy")
	}
}

func TestSixLegacyMasterCopies(t *testing.T) {
	file := filepath.Join(t.TempDir(), "library.json")
	l, e := defaults()
	if e != nil {
		t.Fatal(e)
	}
	l.Packs = nil
	l.StockVersion = 0
	l.RolePackNames = false
	for j, suffix := range []string{"", " +", " ++"} {
		for _, id := range []string{"black", "white"} {
			p, e := rolePack(id, true)
			if e != nil {
				t.Fatal(e)
			}
			p.StockID = ""
			p.Name += suffix
			if j == 0 {
				for _, idx := range []int{0, 2} {
					for k := range p.Wheels[idx].Items {
						p.Wheels[idx].Items[k].Label = ""
					}
				}
			}
			if j == 2 && id == "white" {
				p.Wheels[1].Key = "F6"
			}
			l.Packs = append(l.Packs, p)
		}
	}
	l.Active = 5
	if e := saveLibrary(file, l); e != nil {
		t.Fatal(e)
	}
	cycleLibrary(t, file, false)
	got := loadTestLibrary(t, file)
	if got.lib.Options.Pepper || len(got.lib.Packs) != 3 || len(got.lib.hidden) != 2 || got.lib.Active != 0 {
		t.Fatal("did not deduplicate and hide masters", len(got.lib.Packs))
	}
	if _, ok := got.shortcuts["F6"]; ok {
		t.Fatal("hidden shortcut")
	}
	got.lib.Options.Pepper = true
	visible, e := refreshStock(got.lib, false)
	if e != nil || len(visible.Packs) != 5 || visible.Packs[4].Wheels[1].Key != "F6" {
		t.Fatal("missing original bindings", e)
	}
	cycleLibrary(t, file, true)
	d := diskCopy(t, file)
	if len(d.Packs) != 0 || len(d.Stock) != 0 {
		t.Fatal("assets left after removal")
	}
	cycleLibrary(t, file, false)
	if v := loadTestLibrary(t, file); len(v.lib.Packs) != 3 {
		t.Fatal("empty reinstall")
	}
}

func TestStockForgedIdentityAndCorruption(t *testing.T) {
	l, e := defaults()
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "library.json")
	// Personal data in a v2 library cannot acquire ownership on reinstallation.
	p := l.Packs[0]
	p.StockID = ""
	l.Packs = []Profile{p}
	if err := saveLibrary(file, l); err != nil {
		t.Fatal(err)
	}
	cycleLibrary(t, file, true)
	cycleLibrary(t, file, false)
	d := diskCopy(t, file)
	if len(d.Packs) != 1 || !reflect.DeepEqual(d.Packs[0], p) || len(d.Stock) != 3 {
		t.Fatal("lost identical imported pack")
	}
	d.Stock[1].Index = d.Stock[0].Index
	if err := atomicWrite(file, func(f *os.File) error { return writeLibraryJSON(f, d) }); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(file)
	for _, remove := range []bool{false, true} {
		if e = serviceLibrary(file, remove); e == nil {
			t.Fatal("corrupt slots accepted")
		}
		after, _ := os.ReadFile(file)
		if !bytes.Equal(before, after) {
			t.Fatal("overwrote corrupt library")
		}
	}
}

func TestBuild28RetiredSlot(t *testing.T) {
	l, e := defaults()
	if e != nil {
		t.Fatal(e)
	}
	d, e := compactLibrary(l)
	if e != nil {
		t.Fatal(e)
	}
	d.Options.Volume = 51
	personal := Profile{Name: "Техподдержка", Wheels: []Ring{{Name: "Моё колесо", Kind: "team", Enabled: true, Key: "F1", Items: []Entry{{Text: "Моя фраза", Gain: 100}}}}}
	// Keep a user-deleted core out. Store slots in non-display order, including
	// a hidden master and a user pack with the same name as the retired pack.
	d.Packs = []Profile{personal}
	d.Stock = []stockSlot{slotFor(l.Packs[2], 3), {ID: retiredHelpdesk, Index: 1}, slotFor(l.Packs[0], 0), {ID: "master-white", Index: -1}}
	d.Stock[0].Controls[1].Key = "F6"
	d.Stock[0].Controls[1].Gains[0] = 34
	for active, want := range []int{0, 0, 1, 2} {
		f := filepath.Join(t.TempDir(), "library.json")
		d.Active = active
		if e := atomicWrite(f, func(f *os.File) error { return writeLibraryJSON(f, d) }); e != nil {
			t.Fatal(e)
		}
		cycleLibrary(t, f, false)
		cycleLibrary(t, f, false)
		for _, path := range []string{f, f + ".bak"} {
			disk := diskCopy(t, path)
			if disk.Revision != d.Revision+1 || len(disk.Stock) != 3 || len(disk.Packs) != 1 || !reflect.DeepEqual(disk.Packs[0], personal) {
				t.Fatal("ownership or revision changed", active)
			}
			got := loadTestLibrary(t, path).lib
			if got.retiredStock || got.Active != want || len(got.Packs) != 3 || got.Packs[2].StockID != "matchday" || got.Packs[2].Wheels[1].Key != "F6" || got.Packs[2].Wheels[1].Items[0].Gain != 34 || got.Options.Volume != 51 || len(got.hidden) != 1 {
				t.Fatal("wrong selection, controls or hidden slot", active)
			}
		}
	}
	d.Stock = []stockSlot{{ID: retiredHelpdesk, Index: 0}}
	d.Packs = nil
	d.Active = 0
	got, e := prepareDisk(d)
	if e != nil || len(got.lib.Packs) != 3 || got.lib.Active != 0 {
		t.Fatal("retired-only library", e)
	}
	d.Stock = append(d.Stock, stockSlot{ID: "core", Index: 0})
	if _, e := prepareDisk(d); !errors.Is(e, errSlots) {
		t.Fatal("overlapping slot ignored", e)
	}
}

func TestRetirementNeedsExactBuild27Content(t *testing.T) {
	path := os.Getenv("MW_LIBRARY_27")
	if path == "" {
		t.Skip("needs Build 27 export")
	}
	l := loadTestLibrary(t, path).lib
	l.Packs[2].Wheels[1].Key = "F6"
	l.Packs[2].Wheels[1].Items[1].Gain = 22
	l.Active = 2
	r, e := refreshStock(l, true)
	if e != nil || len(r.Packs) != 3 || r.Active != 0 || personalCount(r.Packs) != 0 {
		t.Fatal("unexpected stock or active profile", e)
	}
	l.Packs[2].Wheels[1].Items[1].Label = "Моя запись"
	r, e = refreshStock(l, true)
	if e != nil || len(r.Packs) != 4 || r.Active != 2 || !reflect.DeepEqual(l.Packs[2], r.Packs[2]) {
		t.Fatal("modified helpdesk lost", e)
	}
}
