package main

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var standardSuffix = regexp.MustCompile(`^ · Стандарт( [2-9]| [1-9][0-9]+)?$`)

func stockName(name, base string) bool {
	return name == base || strings.HasPrefix(name, base) && standardSuffix.MatchString(strings.TrimPrefix(name, base))
}

// Earlier releases used the same pair of titles for two unrelated sets.
// A familiar title is only a candidate. Compare every wheel and every WAV.
func oldTitle(name string) string {
	raw := strings.ReplaceAll(packName(name), "ё", "е")
	return strings.TrimSpace(strings.TrimRight(raw, " +"))
}
func legacyID(p Profile, all []Profile) string {
	for _, base := range all {
		candidate := stockName(p.Name, base.Name)
		switch base.StockID {
		case "support", "master-black":
			candidate = candidate || oldTitle(p.Name) == "черный мастер" || oldTitle(p.Name) == "саппорт"
		case "core", "master-white":
			candidate = candidate || oldTitle(p.Name) == "белый мастер" || oldTitle(p.Name) == "кор"
		}
		if !candidate || len(p.Wheels) != len(base.Wheels) {
			continue
		}
		if sameContent(p, base) {
			return base.StockID
		}
		if matchesLegacyExport(p, base.Name, previousStock[base.StockID]) {
			return base.StockID
		}
	}
	if stockName(p.Name, "Техподдержка") && matchesLegacyExport(p, "Техподдержка", previousStock[retiredHelpdesk]) {
		return retiredHelpdesk
	}
	return ""
}

// v1 had no ownership metadata. Allow only changes to controls on a
// recognized export. Do not load or ship an obsolete recording to match it.
func matchesLegacyExport(p Profile, name string, digests []string) bool {
	keys := [...]string{"F10", "F11", "F8", "F7"}
	random := [...]string{"F9", "F12", "", ""}
	if len(digests) == 0 || len(p.Wheels) > len(keys) {
		return false
	}
	p.Name = name
	p.Wheels = slices.Clone(p.Wheels)
	for i := range p.Wheels {
		w := &p.Wheels[i]
		w.Key, w.Random, w.Enabled = keys[i], random[i], true
		w.Items = slices.Clone(w.Items)
		for j := range w.Items {
			w.Items[j].Gain = 100
		}
	}
	h := sha256.New()
	return writePack(h, p) == nil && slices.Contains(digests, fmt.Sprintf("%x", h.Sum(nil)))
}

// This one-time step never processes a v2 personal profile, even if an
// exported and re-imported pack is identical to an original.
func identifyLegacy(l Library) (Library, error) {
	if l.StockVersion >= stockVersion || l.fromSlots {
		return l, nil
	}
	all, e := catalogPacks(true)
	if e != nil {
		return l, e
	}
	l.Packs = slices.Clone(l.Packs)
	for i, p := range l.Packs {
		l.Packs[i].StockID = legacyID(p, all)
	}
	return l, nil
}

// Keep relative order and active selection. Refresh recognized factory
// material from the executable, retaining only the user's controls.
// Old restores could leave several copies. Prefer the active copy's controls.
func refreshStock(l Library, restore bool) (Library, error) {
	if l.StockVersion > stockVersion {
		return Library{}, errSlots
	}
	old, e := identifyLegacy(l)
	if e != nil {
		return Library{}, e
	}
	available, e := catalogPacks(l.Options.Pepper)
	if e != nil {
		return Library{}, e
	}
	next := old
	next.Packs = nil
	next.hidden = nil
	next.Active = 0
	next.StockVersion = stockVersion
	next.RolePackNames = true
	next.fromSlots = false
	personal := map[string]bool{}
	controls := map[string]stockSlot{}
	for _, s := range old.hidden {
		controls[s.ID] = s
	}
	for i, p := range old.Packs {
		if p.StockID == "" {
			personal[packName(p.Name)] = true
			continue
		}
		if _, ok := controls[p.StockID]; !ok || i == old.Active {
			controls[p.StockID] = slotFor(p, -1)
		}
	}
	seen := map[string]int{}
	add := func(id string) error {
		c, ok := controls[id]
		if !ok {
			c = stockSlot{ID: id}
		}
		p, e := c.materialize()
		if e != nil {
			return e
		}
		p.Name = freeName(personal, p.Name)
		seen[id] = len(next.Packs)
		next.Packs = append(next.Packs, p)
		return nil
	}
	for i, p := range old.Packs {
		if p.StockID == "" {
			if i == old.Active {
				next.Active = len(next.Packs)
			}
			next.Packs = append(next.Packs, p)
			continue
		}
		if p.StockID == retiredHelpdesk || isMaster(p.StockID) && !l.Options.Pepper {
			continue
		}
		if _, ok := seen[p.StockID]; !ok {
			if err := add(p.StockID); err != nil {
				return Library{}, err
			}
		}
		if i == old.Active {
			next.Active = seen[p.StockID]
		}
	}
	if !l.Options.Pepper {
		for _, id := range []string{"master-black", "master-white"} {
			if c, ok := controls[id]; ok {
				next.hidden = append(next.hidden, c)
			}
		}
	}
	for _, base := range available {
		if _, ok := seen[base.StockID]; ok {
			continue
		}
		if restore || isMaster(base.StockID) || len(next.Packs) == 0 {
			if e := add(base.StockID); e != nil {
				return Library{}, e
			}
		}
	}
	return next, nil
}

func upgradeStock(s *session) (*session, error) {
	if s.lib.StockVersion == stockVersion {
		if s.lib.retiredStock {
			// The v2 reader already removed the slot. Keep deleted packs
			// deleted and preserve the v2 format for a Build 28 rollback.
			l := s.lib
			l.retiredStock = false
			l.Revision++
			return compileExisting(l, l.Packs)
		}
		return s, nil
	}
	l, e := refreshStock(s.lib, true)
	if e != nil {
		return nil, e
	}
	l.Revision++
	return compileExisting(l, s.lib.Packs)
}

func (s *Studio) restoreStock(rev int) (Library, error) {
	old := s.current.Load().lib
	if rev != old.Revision {
		return Library{}, errRevision
	}
	l, e := refreshStock(old, true)
	if e != nil {
		return Library{}, e
	}
	if old.StockVersion == stockVersion && len(l.Packs) == len(old.Packs) {
		return editorState(old), nil
	}
	if e = s.store(l); e != nil {
		return Library{}, e
	}
	l.Revision++
	return editorState(l), nil
}

func (s *Studio) setStockOptions(rev int, o Preferences) (Library, error) {
	old := s.current.Load().lib
	if old.Revision != rev {
		return Library{}, errRevision
	}
	if old.Options.Pepper == o.Pepper {
		return Library{}, errSlots
	}
	next := old
	next.Options = o
	l, e := refreshStock(next, false)
	if e != nil {
		return Library{}, e
	}
	if e = s.store(l); e != nil {
		return Library{}, e
	}
	l.Revision++
	return editorState(l), nil
}
