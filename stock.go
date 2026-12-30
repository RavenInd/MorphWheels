package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Independent of the library format and build number. Do not bring back
// deliberately deleted packs every time a user restarts the app.
const stockVersion = 1

func fillStockAudio(folder, group string, r *Ring) error {
	path := "packs/" + folder + "/" + group
	files, err := builtins.ReadDir(path)
	if err != nil {
		return err
	}
	if len(files) != len(r.Items) {
		return fmt.Errorf("%s: expected %d clips, got %d", path, len(r.Items), len(files))
	}
	for i, f := range files {
		b, err := builtins.ReadFile(path + "/" + f.Name())
		if err != nil {
			return err
		}
		r.Items[i].Sound = b
	}
	return nil
}

// The pack manifest holds the labels and bindings. WAVs follow the same
// order as the items and are already in the canonical format.
func readStockPack(id string) (Profile, error) {
	var p Profile
	data, err := builtins.ReadFile("packs/" + id + "/pack.json")
	if err != nil {
		return p, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err = endJSON(d, d.Decode(&p)); err != nil {
		return p, err
	}
	if len(p.Wheels) != 4 || p.Wheels[1].Kind != "sound" || p.Wheels[3].Kind != "sound" {
		return p, fmt.Errorf("invalid stock manifest: %s", id)
	}
	for i, group := range []string{"audio", "reactions"} {
		if err = fillStockAudio(id, group, &p.Wheels[1+i*2]); err != nil {
			return p, err
		}
	}
	return p, nil
}

// Digests of the actual v1 exports from RC1, including every label, text
// and canonical WAV. Never infer ownership from a title or a '+' suffix.
var previousStock = map[string]string{
	supportPack: "1be8735742fe2ecee2222b803e43f800b3f8b99f171d89fa27812234af1d0496",
	corePack:    "ccd4e32a14aebfa84410946317747dfd5b0f3505f26f1814a978d30d80b242c0",
}

// Compare content independently of the user's bindings, mute state and
// gains. On a proven match transfer those preferences to the new audio.
func matchStock(p, stock Profile) (Profile, bool) {
	if len(p.Wheels) != len(stock.Wheels) {
		return p, false
	}
	same := true
	for i, r := range p.Wheels {
		expected := stock.Wheels[i]
		if r.Kind != expected.Kind || r.Name != expected.Name || len(r.Items) != len(expected.Items) {
			return p, false
		}
		for j, v := range r.Items {
			item := expected.Items[j]
			if v.Label != item.Label || v.Text != item.Text {
				return p, false
			}
			if !bytes.Equal(v.Sound, item.Sound) {
				same = false
			}
		}
	}
	if same {
		return p, true
	}
	digest, ok := previousStock[stock.Name]
	if !ok || p.Name != stock.Name {
		return p, false
	}
	normalized := stock
	normalized.Wheels = slices.Clone(stock.Wheels)
	for i, r := range p.Wheels {
		w := &normalized.Wheels[i]
		w.Items = slices.Clone(w.Items)
		for j, v := range r.Items {
			w.Items[j].Sound = v.Sound
		}
	}
	h := sha256.New()
	if writePack(h, normalized) != nil || fmt.Sprintf("%x", h.Sum(nil)) != digest {
		return p, false
	}
	for i, r := range p.Wheels {
		w := &normalized.Wheels[i]
		w.Key, w.Random, w.Enabled = r.Key, r.Random, r.Enabled
		for j, v := range r.Items {
			w.Items[j].Sound = stock.Wheels[i].Items[j].Sound
			w.Items[j].Gain = v.Gain
		}
	}
	return normalized, true
}

// Work on a new slice. Never remove, reorder or overwrite an unrelated
// pack. Existing clip references stay valid until a successful save.
func mergeStock(l Library, stock []Profile) (Library, error) {
	next := l
	next.Packs = slices.Clone(l.Packs)
	byName := make(map[string]int)
	for i, p := range next.Packs {
		byName[strings.ToLower(strings.TrimSpace(p.Name))] = i
	}
	for _, p := range stock {
		name := p.Name
		for n := 0; ; n++ {
			key := strings.ToLower(name)
			idx, exists := byName[key]
			if !exists {
				if len(next.Packs) >= 32 {
					return l, errors.New("Освободи место для стандартных паков. Лимит — 32 пака")
				}
				p.Name = name
				byName[key] = len(next.Packs)
				next.Packs = append(next.Packs, p)
				break
			}
			if updated, ok := matchStock(next.Packs[idx], p); ok {
				next.Packs[idx] = updated
				break
			}
			name = p.Name + " · Стандарт"
			if n > 0 {
				name += fmt.Sprintf(" %d", n+1)
			}
		}
	}
	next.StockVersion = stockVersion
	return next, nil
}

func upgradeStock(s *session) (*session, error) {
	if s.lib.StockVersion >= stockVersion {
		return s, nil
	}
	stock, err := defaults()
	if err != nil {
		return nil, err
	}
	l, err := mergeStock(s.lib, stock.Packs)
	if err != nil {
		return nil, err
	}
	l.Revision++
	return compileExisting(l, s.lib.Packs)
}

// Restore server-side, without sending the entire audio library through
// the web view. The normal revision guard protects concurrent edits.
func (s *Studio) restoreStock(rev int) (Library, error) {
	old := s.current.Load().lib
	if old.Revision != rev {
		return Library{}, errRevision
	}
	stock, err := defaults()
	if err != nil {
		return Library{}, err
	}
	l, err := mergeStock(old, stock.Packs)
	if err != nil {
		return Library{}, err
	}
	if err = s.store(l); err != nil {
		return Library{}, err
	}
	l.Revision++
	return editorState(l), nil
}
