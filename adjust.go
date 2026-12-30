package main

import "errors"

// Immutable snapshots let the overlay finish reading a previous revision.
// Copy only the changed path. Keep clip buffers shared and read-only.
type adjustment struct {
	Revision              int
	Volume, Active, Wheel *int
	Enabled               *bool
	Options               *Preferences
}

func (s *Studio) adjust(a adjustment) error {
	l := s.current.Load().lib
	if a.Revision != l.Revision {
		return errors.New("Настройки уже изменились. Перезагрузи страницу")
	}
	changes := 0
	for _, present := range []bool{a.Options != nil, a.Active != nil, a.Volume != nil, a.Wheel != nil} {
		if present {
			changes++
		}
	}
	if changes != 1 || (a.Wheel == nil) != (a.Enabled == nil) {
		return errors.New("Проверь параметры изменения")
	}
	switch {
	case a.Options != nil:
		if l.Options.Pepper != a.Options.Pepper {
			return errSlots
		}
		l.Options = *a.Options
	case a.Active != nil:
		l.Active = *a.Active
	case a.Volume != nil:
		l.Options.Volume = *a.Volume
	case a.Wheel != nil:
		i := *a.Wheel
		if i < 0 || i >= len(l.Packs[l.Active].Wheels) {
			return errors.New("Колесо не найдено")
		}
		l.Packs = append([]Profile(nil), l.Packs...)
		p := &l.Packs[l.Active]
		p.Wheels = append([]Ring(nil), p.Wheels...)
		p.Wheels[i].Enabled = *a.Enabled
	}
	return s.store(l)
}
