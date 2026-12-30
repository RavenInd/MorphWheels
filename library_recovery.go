package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// Called with the Studio lock. Keep the only good copy untouched. A crash
// after archiving the damaged original is just another backup-only launch.
func startLibrary(file string) (*session, bool, error) {
	current, err := readLibraryFile(file)
	if err == nil {
		return current, false, nil
	}
	missing := os.IsNotExist(err)
	var pathErr *os.PathError
	if !missing && (errors.Is(err, errLibraryPath) || errors.As(err, &pathErr)) {
		return nil, false, err
	}
	backup := file + ".bak"
	previous, bErr := readLibraryFile(backup)
	if bErr != nil {
		if missing && os.IsNotExist(bErr) {
			s, e := loadLibrary(file)
			return s, false, e
		}
		return nil, false, fmt.Errorf("Не удалось восстановить библиотеку. Сохрани library.json и library.json.bak для восстановления. %w", errors.Join(err, bErr))
	}
	tmp, e := stageWrite(file, copyGeneration(backup))
	if e != nil {
		return nil, false, e
	}
	defer os.Remove(tmp)
	if !missing {
		if e = os.Rename(file, fmt.Sprintf("%s.damaged-%d", file, time.Now().UnixNano())); e != nil {
			return nil, false, e
		}
	}
	if e = os.Rename(tmp, file); e != nil {
		return nil, false, e
	}
	return previous, true, nil
}

func copyGeneration(path string) func(*os.File) error {
	return func(out *os.File) error {
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		n, err := io.Copy(out, io.LimitReader(in, maxLibrary+1))
		if err == nil && n > maxLibrary {
			return errLibrarySize
		}
		return err
	}
}

type libraryChange struct {
	path, tmp string
	before    os.FileInfo
}
type libraryPlan struct {
	main, backup libraryChange
	undoBackup   string
}

func (p *libraryPlan) close() {
	for _, name := range []string{p.main.tmp, p.backup.tmp, p.undoBackup} {
		if name != "" {
			os.Remove(name)
		}
	}
}

func (c *libraryChange) inspect() error {
	info, err := os.Lstat(c.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s · %w", c.path, errLibraryPath)
	}
	c.before = info
	return nil
}

func (c *libraryChange) unchanged() bool {
	now, e := os.Lstat(c.path)
	if c.before == nil {
		return os.IsNotExist(e)
	}
	return e == nil && now.Mode().IsRegular() && os.SameFile(c.before, now) && now.Size() == c.before.Size() && now.ModTime() == c.before.ModTime()
}

func (c *libraryChange) prepare(remove bool) error {
	if c.before == nil {
		return nil
	}
	old, err := readLibraryFile(c.path)
	if err != nil {
		return fmt.Errorf("%s · %w", c.path, err)
	}
	next, err := changedLibrary(old, remove)
	if err != nil || next == nil {
		return err
	}
	c.tmp, err = stageWrite(c.path, func(f *os.File) error { return writeLibraryJSON(f, *next) })
	return err
}

// A new main file must come from the backup if one exists. Conversely,
// create a first backup only on migration, not during a fresh installation.
func prepareLibraryChange(file string, remove bool) (*libraryPlan, error) {
	p := &libraryPlan{main: libraryChange{path: file}, backup: libraryChange{path: file + ".bak"}}
	if e := p.main.inspect(); e != nil {
		return nil, e
	}
	if e := p.backup.inspect(); e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			p.close()
		}
	}()
	if e := p.main.prepare(remove); e != nil {
		return nil, e
	}
	if e := p.backup.prepare(remove); e != nil {
		return nil, e
	}
	var e error
	switch {
	case !remove && p.main.before == nil && p.backup.before != nil:
		src := p.backup.tmp
		if src == "" {
			src = p.backup.path
		}
		p.main.tmp, e = stageWrite(file, copyGeneration(src))
	case !remove && p.main.tmp != "" && p.backup.before == nil:
		p.backup.tmp, e = stageWrite(p.backup.path, copyGeneration(p.main.tmp))
	}
	if e != nil {
		return nil, e
	}
	if p.main.tmp != "" && p.backup.tmp != "" && p.backup.before != nil {
		p.undoBackup, e = stageWrite(p.backup.path, copyGeneration(p.backup.path))
		if e != nil {
			return nil, e
		}
	}
	ok = true
	return p, nil
}

// Publish backup first, main last. If the process dies between renames,
// the old primary still requests migration and each file is valid on its
// own. A normal second-rename failure rolls back the first one immediately.
func (p *libraryPlan) publish(rename func(string, string) error) error {
	if !p.main.unchanged() || !p.backup.unchanged() {
		return errRevision
	}
	if p.backup.tmp != "" {
		if e := rename(p.backup.tmp, p.backup.path); e != nil {
			return e
		}
	}
	if p.main.tmp == "" {
		return nil
	}
	if e := rename(p.main.tmp, p.main.path); e != nil {
		var undo error
		if p.undoBackup != "" {
			undo = rename(p.undoBackup, p.backup.path)
		} else if p.backup.tmp != "" {
			undo = os.Remove(p.backup.path)
		}
		return errors.Join(e, undo)
	}
	return nil
}
