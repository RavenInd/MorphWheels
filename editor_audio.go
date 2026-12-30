package main

import (
	"errors"
	"net/http"
	"slices"
)

// References exist only on the authenticated editor connection. They index an
// immutable snapshot, never a path supplied by a pack. The enclosing revision
// must match on both reads and writes.
type clipRef struct {
	Pack, Wheel, Item, Bytes int
}

var errClip = errors.New("Клип недоступен. Обнови окно")
var errRevision = errors.New("Настройки уже изменились. Перезагрузи страницу")

func editorState(l Library) Library {
	l.Packs = slices.Clone(l.Packs)
	for i := range l.Packs {
		p := &l.Packs[i]
		p.Wheels = slices.Clone(p.Wheels)
		for j := range p.Wheels {
			r := &p.Wheels[j]
			r.Items = slices.Clone(r.Items)
			if r.Kind != "sound" {
				continue
			}
			for k := range r.Items {
				it := &r.Items[k]
				it.Clip = &clipRef{i, j, k, len(it.Sound)}
				it.Sound = nil
			}
		}
	}
	return l
}

func (c clipRef) sound(l Library) ([]byte, error) {
	if c.Pack < 0 || c.Pack >= len(l.Packs) {
		return nil, errClip
	}
	ws := l.Packs[c.Pack].Wheels
	if c.Wheel < 0 || c.Wheel >= len(ws) || ws[c.Wheel].Kind != "sound" {
		return nil, errClip
	}
	items := ws[c.Wheel].Items
	if c.Item < 0 || c.Item >= len(items) || c.Bytes <= 44 || len(items[c.Item].Sound) != c.Bytes {
		return nil, errClip
	}
	return items[c.Item].Sound, nil
}

// Changes to order, label or gain do not copy PCM. New uploads carry Sound
// directly. Never interpret references from an imported .gdpack as audio.
func resolveEditor(l *Library, old Library) error {
	if l.Revision != old.Revision {
		return errRevision
	}
	for i, p := range l.Packs {
		for _, r := range p.Wheels {
			for k := range r.Items {
				it := &r.Items[k]
				if it.Clip == nil {
					if r.Kind == "sound" {
						l.Packs[i].StockID = ""
					}
					continue
				}
				if r.Kind != "sound" || it.Sound != nil {
					return errClip
				}
				b, err := it.Clip.sound(old)
				if err != nil {
					return err
				}
				if old.Packs[it.Clip.Pack].StockID != p.StockID {
					l.Packs[i].StockID = ""
				}
				it.Sound = b
				it.Clip = nil
			}
		}
	}
	return reconcileEditor(l, old)
}

func (s *Studio) editorMedia(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Revision int
		Clip     *clipRef
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if err := parseJSON(r, &req); err != nil {
		return err
	}
	l := s.current.Load().lib
	if req.Revision != l.Revision {
		return errRevision
	}
	if r.URL.Path == "/pack-file" {
		w.Header().Set("Content-Type", "application/json")
		// Once streaming has started, a disconnected client must not receive an
		// appended JSON error masquerading as part of the downloaded pack.
		if err := writePack(w, l.Packs[l.Active]); err != nil {
			panic(http.ErrAbortHandler)
		}
		return nil
	}
	if req.Clip == nil {
		return errClip
	}
	data, e := req.Clip.sound(l)
	if e != nil {
		return e
	}
	w.Header().Set("Content-Type", "audio/wav")
	_, _ = w.Write(data)
	return nil
}
