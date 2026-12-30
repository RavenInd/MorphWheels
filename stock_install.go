package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
)

var errLibraryPath = errors.New("Неизвестный тип файла библиотеки")

// Hold the same exclusive port as Studio while installing or publishing.
func withLibraryLock(fn func() error) error {
	ln, e := net.Listen("tcp4", "127.0.0.1:47381")
	if e != nil {
		return errors.New("Закрой MorphWheels и повтори установку или удаление")
	}
	defer ln.Close()
	return fn()
}

func installedLibrary() error {
	root, e := os.UserConfigDir()
	if e != nil {
		return e
	}
	return withLibraryLock(func() error {
		if err := serviceLibrary(filepath.Join(root, "GachiDuo", "library.json"), false); err != nil {
			return fmt.Errorf("Не удалось обновить библиотеку. Личные паки сохранены. %w", err)
		}
		return nil
	})
}

func serviceLibrary(file string, remove bool) error {
	plan, err := prepareLibraryChange(file, remove)
	if err != nil {
		return err
	}
	defer plan.close()
	return plan.publish(os.Rename)
}

// Preserve the two generations independently, including personal profiles
// that exist only in the previous revision.
func changedLibrary(old *session, remove bool) (*Library, error) {
	if remove {
		if old.lib.fromSlots && old.lib.StockVersion == 0 {
			return nil, nil
		}
		next, err := personalOnly(old.lib)
		next.Revision++
		return &next, err
	}
	if old.lib.StockVersion == stockVersion && !old.lib.retiredStock {
		return nil, nil
	}
	updated, err := upgradeStock(old)
	if err != nil {
		return nil, err
	}
	next, err := compactLibrary(updated.lib)
	return &next, err
}

func personalOnly(l Library) (Library, error) {
	old, e := identifyLegacy(l)
	if e != nil {
		return Library{}, e
	}
	next := old
	next.Packs = []Profile{}
	next.Active = 0
	next.Stock = nil
	next.hidden = nil
	next.Version = diskVersion
	next.StockVersion = 0
	next.RolePackNames = true
	for i, p := range old.Packs {
		if p.StockID != "" {
			continue
		}
		if old.Active == i {
			next.Active = len(next.Packs)
		}
		next.Packs = append(next.Packs, p)
	}
	return next, nil
}

// Validate and stage both generations before touching Steam, the microphone
// or login entries. A damaged file is never silently repaired by uninstall.
func removalLibrary(file string, keep func(error) bool) (*libraryPlan, error) {
	plan, err := prepareLibraryChange(file, true)
	if err != nil && keep(err) {
		return nil, nil
	}
	return plan, err
}

// The installed program can already contain the new files. Retain the old
// bundle and the resume mode until migration has succeeded, including retries.
func finalizeUpdate(file string, retire func() error) error {
	if err := serviceLibrary(file, false); err != nil {
		return fmt.Errorf("Не удалось обновить библиотеку. Повтори установку тем же установщиком. %w", err)
	}
	return retire()
}
