package main

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// On disk v2 contains only personal profiles and their complete media.
// A slot is a reference into the running executable, never an audio source.
// Index -1 keeps a hidden Master's controls without registering shortcuts.
const diskVersion = 2
const maxProfiles = 32 + 6

type stockSlot struct {
	ID       string
	Index    int
	Controls []stockControl
}
type stockControl struct {
	Key, Random string
	Enabled     bool
	Gains       []int
}

var errSlots = errors.New("Повреждены ссылки на стандартные паки")
var starterCatalog = sync.OnceValues(func() ([]Profile, error) {
	l, e := defaults()
	return l.Packs, e
})
var masterCatalog = sync.OnceValues(func() ([]Profile, error) {
	var profiles []Profile
	for _, id := range []string{"black", "white"} {
		p, e := rolePack(id, true)
		if e != nil {
			return nil, e
		}
		profiles = append(profiles, p)
	}
	return profiles, nil
})

func catalogPacks(pepper bool) ([]Profile, error) {
	basic, e := starterCatalog()
	if e != nil || !pepper {
		return basic, e
	}
	masters, e := masterCatalog()
	if e != nil {
		return nil, e
	}
	return slices.Concat(basic, masters), nil
}
func isMaster(id string) bool { return id == "master-black" || id == "master-white" }
func stockTemplate(id string) (Profile, bool) {
	if id == "" {
		return Profile{}, false
	}
	var list []Profile
	if isMaster(id) {
		list, _ = masterCatalog()
	} else {
		list, _ = starterCatalog()
	}
	for _, v := range list {
		if v.StockID == id {
			return v, true
		}
	}
	return Profile{}, false
}
func personalCount(packs []Profile) int {
	n := 0
	for _, p := range packs {
		if p.StockID == "" {
			n++
		}
	}
	return n
}

func slotFor(p Profile, index int) stockSlot {
	slot := stockSlot{ID: p.StockID, Index: index}
	for _, w := range p.Wheels {
		c := stockControl{Key: w.Key, Random: w.Random, Enabled: w.Enabled}
		for _, it := range w.Items {
			c.Gains = append(c.Gains, it.Gain)
		}
		slot.Controls = append(slot.Controls, c)
	}
	return slot
}

// Clone all editable fields. Media is immutable for the lifetime of a snapshot.
func (slot stockSlot) materialize() (Profile, error) {
	p, ok := stockTemplate(slot.ID)
	if !ok {
		return Profile{}, errSlots
	}
	p.Wheels = slices.Clone(p.Wheels)
	for i := range p.Wheels {
		w := &p.Wheels[i]
		w.Items = slices.Clone(w.Items)
		if i < len(slot.Controls) {
			ctrl := slot.Controls[i]
			w.Key, w.Random, w.Enabled = ctrl.Key, ctrl.Random, ctrl.Enabled
			for j, g := range ctrl.Gains {
				if j < len(w.Items) {
					w.Items[j].Gain = g
				}
			}
		}
	}
	if _, e := validProfile(p); e != nil {
		return Profile{}, e
	}
	return p, nil
}

func sameContent(p, base Profile) bool {
	if len(p.Wheels) != len(base.Wheels) {
		return false
	}
	for i, r := range p.Wheels {
		w := base.Wheels[i]
		if r.Name != w.Name || r.Kind != w.Kind || len(r.Items) != len(w.Items) {
			return false
		}
		for j, it := range r.Items {
			v := w.Items[j]
			if it.Clip != nil || it.Text != v.Text || it.Label != v.Label || !bytes.Equal(it.Sound, v.Sound) {
				return false
			}
		}
	}
	return true
}
func packName(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
func freeName(used map[string]bool, base string) string {
	name := base
	for i := 1; used[packName(name)]; i++ {
		name = base + " · Стандарт"
		if i > 1 {
			name += fmt.Sprintf(" %d", i)
		}
	}
	used[packName(name)] = true
	return name
}

func compactLibrary(l Library) (Library, error) {
	dst := l
	dst.Version = diskVersion
	dst.Packs = []Profile{}
	dst.Stock = slices.Clone(l.hidden)
	dst.hidden = nil
	dst.retiredStock = false
	seen := map[string]bool{}
	for _, s := range dst.Stock {
		if s.Index != -1 || !isMaster(s.ID) || seen[s.ID] || l.Options.Pepper {
			return Library{}, errSlots
		}
		seen[s.ID] = true
	}
	for i, p := range l.Packs {
		base, ok := stockTemplate(p.StockID)
		if p.StockID != "" && ok && !seen[p.StockID] && (l.Options.Pepper || !isMaster(p.StockID)) && sameContent(p, base) && stockName(p.Name, base.Name) {
			dst.Stock = append(dst.Stock, slotFor(p, i))
			seen[p.StockID] = true
		} else {
			p.StockID = ""
			dst.Packs = append(dst.Packs, p)
		}
	}
	if len(dst.Packs) > 32 {
		return Library{}, errors.New("Лимит — 32 личных пака")
	}
	return dst, nil
}

func expandLibrary(d Library) (Library, error) {
	if d.Version != diskVersion || d.StockVersion == 0 && len(d.Stock) != 0 || d.StockVersion < 0 || d.StockVersion > stockVersion || len(d.Stock) > 6 || len(d.Packs) > 32 {
		return Library{}, errSlots
	}
	l := d
	l.Version = 1
	l.Stock = nil
	l.fromSlots = d.StockVersion < stockVersion
	names := map[string]bool{}
	for _, p := range d.Packs {
		if p.StockID != "" {
			return Library{}, errSlots
		}
		names[packName(p.Name)] = true
	}
	n := len(d.Packs)
	for _, slot := range d.Stock {
		if slot.Index >= 0 {
			n++
		}
	}
	if n == 0 && len(d.Stock) == 0 && d.StockVersion == 0 {
		// Uninstalled with no user packs. Only settings are left.
		v, e := defaults()
		if e != nil {
			return Library{}, e
		}
		l.Packs = v.Packs
		l.Active = 0
		return l, nil
	}
	l.Packs = make([]Profile, n)
	seen := map[string]bool{}
	retired := -1
	for _, slot := range d.Stock {
		if seen[slot.ID] || slot.Index < -1 || slot.Index >= n || (slot.Index < 0) != (!d.Options.Pepper && isMaster(slot.ID)) {
			return Library{}, errSlots
		}
		seen[slot.ID] = true
		if slot.Index < 0 {
			if _, err := slot.materialize(); err != nil {
				return Library{}, err
			}
			l.hidden = append(l.hidden, slot)
			continue
		}
		if l.Packs[slot.Index].StockID != "" {
			return Library{}, errSlots
		}
		// Reserve the original index until all slot positions and personal
		// profiles have been validated. The retired WAVs are no longer shipped.
		if slot.ID == retiredHelpdesk {
			retired = slot.Index
			l.Packs[retired].StockID = slot.ID
			continue
		}
		p, e := slot.materialize()
		if e != nil {
			return Library{}, e
		}
		p.Name = freeName(names, p.Name)
		l.Packs[slot.Index] = p
	}
	j := 0
	for i, p := range l.Packs {
		if p.StockID == "" {
			l.Packs[i] = d.Packs[j]
			j++
		}
	}
	if retired >= 0 {
		if l.Active < 0 || l.Active >= n {
			return Library{}, errSlots
		}
		l.Packs = slices.Delete(l.Packs, retired, retired+1)
		if l.Active == retired {
			l.Active = 0
		} else if l.Active > retired {
			l.Active--
		}
		if len(l.Packs) == 0 {
			fresh, e := defaults()
			if e != nil {
				return Library{}, e
			}
			l.Packs = fresh.Packs
		}
		l.retiredStock = true
	}
	return l, nil
}

// StockIDs on the editor wire are only hints. Accept one unchanged descendant
// of an existing slot. Raw uploads and copied profiles always remain personal.
func reconcileEditor(l *Library, old Library) error {
	if l.Options.Pepper != old.Options.Pepper {
		return errSlots
	}
	l.hidden = old.hidden
	l.StockVersion = old.StockVersion
	l.RolePackNames = old.RolePackNames
	available := map[string]Profile{}
	for _, p := range old.Packs {
		if p.StockID != "" {
			available[p.StockID] = p
		}
	}
	for i, p := range l.Packs {
		if p.StockID == "" {
			continue
		}
		prev, ok := available[p.StockID]
		if !ok || prev.Name != p.Name || !sameContent(p, prev) {
			l.Packs[i].StockID = ""
			continue
		}
		delete(available, p.StockID)
	}
	return nil
}
