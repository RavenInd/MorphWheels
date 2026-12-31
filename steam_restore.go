package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Windows stores per-account launch changes in the application's config
// directory. Never infer ownership from the user currently logged in to Steam.
var launchJournalName = regexp.MustCompile(`^steam-([1-9][0-9]{0,9})\.json(\.pending|\.voice|\.mw31)?$`)

func steamRemovalIDs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	seen := map[string]bool{}
	for _, entry := range entries {
		match := launchJournalName.FindStringSubmatch(entry.Name())
		if match == nil || seen[match[1]] {
			continue
		}
		id := match[1]
		if _, err := strconv.ParseUint(id, 10, 32); err != nil {
			continue
		}
		ids = append(ids, id)
		seen[id] = true
	}
	return ids, nil
}

// A record contains options, never a trusted filesystem path. Even if two
// Steam installations have identical options we cannot pick one by ID alone.
func steamRestorePath(roots []string, id string) (string, error) {
	if !validSteamID.MatchString(id) {
		return "", badSteam
	}
	var found string
	for _, root := range roots {
		if !filepath.IsAbs(root) {
			continue
		}
		p := filepath.Clean(root)
		missing := false
		for _, part := range []string{"", "userdata", id, "config", "localconfig.vdf"} {
			p = filepath.Join(p, part)
			st, err := os.Lstat(p)
			if os.IsNotExist(err) {
				missing = true
				break
			}
			if err != nil {
				return "", err
			}
			if st.Mode()&os.ModeSymlink != 0 || (part == "localconfig.vdf" && !st.Mode().IsRegular()) || (part != "localconfig.vdf" && !st.IsDir()) {
				return "", errors.New("не удалось подтвердить путь профиля")
			}
		}
		if missing {
			continue
		}
		if found != "" && found != p {
			return "", errors.New("профиль найден в нескольких папках Steam")
		}
		found = p
	}
	if found == "" {
		return "", errors.New("не найден localconfig.vdf")
	}
	return found, nil
}

func readLaunchChange(path string) (optionChange, error) {
	var c optionChange
	st, err := os.Lstat(path)
	if err != nil {
		return c, err
	}
	if !st.Mode().IsRegular() || st.Size() > 128<<10 {
		return c, badSteam
	}
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &c) != nil || c.After == "" || !c.Existed && c.Before != "" {
		return c, badSteam
	}
	return c, nil
}

// Reconstruct the whole edit before writing anything. In particular, do not
// strip +exec and then discover that the rest of the options were edited.
func undoLaunchChange(data []byte, id string, c optionChange, voiceOnly bool) ([]byte, error) {
	span, err := launchSpan(data)
	if err != nil {
		return nil, err
	}
	current := string(data[span.start:span.end])
	original := span.present == c.Existed && current == c.Before
	if !original && (!span.present || (current != c.After && (voiceOnly || current != c.After+" "+voiceExec(id)))) {
		return nil, errors.New("параметры запуска изменены вручную, оставлены без изменений")
	}
	next := data
	if !original {
		next = span.patch(data, c.Before, !c.Existed)
	}
	// Never use arbitrary journal text as the replacement. Derive the exact
	// change this client could have made from the reconstructed launch options.
	after, derived, err := planFlag(next)
	if err != nil {
		return nil, badSteam
	}
	if voiceOnly {
		if !c.Existed || derived.After != "" || c.After != c.Before+" "+voiceExec(id) {
			return nil, badSteam
		}
		after, err = planSteam(next, id, steamBefore)
		if err != nil {
			return nil, badSteam
		}
	} else if derived != c {
		return nil, badSteam
	}
	if !original && c.Existed {
		if !voiceOnly && current != c.After {
			after, err = planSteam(after, id, steamBefore)
		}
		if err != nil || !bytes.Equal(after, data) {
			return nil, badSteam
		}
	}
	return next, nil
}

func restoreSteamLaunch(path, record, id string, closed func() bool) error {
	if !validSteamID.MatchString(id) || !closed() {
		return errors.New("сначала закрой Steam и Dota 2")
	}
	// A crash may leave the pending copy, the committed copy, or both.
	var files []string
	var change optionChange
	voiceOnly := false
	for _, name := range []string{record, record + ".pending", record + ".voice"} {
		c, err := readLaunchChange(name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if len(files) > 0 && (c != change || name == record+".voice") {
			return badSteam
		}
		files = append(files, name)
		change = c
		voiceOnly = name == record+".voice"
	}
	if len(files) == 0 {
		return nil
	}
	data, err := readSteam(path)
	if err != nil {
		return err
	}
	next, err := undoLaunchChange(data, id, change, voiceOnly)
	if err != nil {
		return err
	}
	if err = writeOptions(path, data, next, closed); err != nil {
		return err
	}
	// A retry after a crash between restoring the VDF and deleting the journal
	// also comes here. Verify the original state before retiring the evidence.
	now, err := readSteam(path)
	if err != nil || !bytes.Equal(now, next) || !closed() {
		return badSteam
	}
	for _, file := range files {
		if current, err := readLaunchChange(file); err != nil || current != change {
			return badSteam
		}
		if err = os.Remove(file); err != nil {
			return err
		}
	}
	return nil
}

func restoreSteamProfiles(dir string, roots, ids []string, closed func() bool) error {
	var failures []error
	for _, id := range ids {
		path, err := steamRestorePath(roots, id)
		record := steamRecord(dir, id)
		if _, e := os.Lstat(record + ".mw31"); err == nil && !os.IsNotExist(e) {
			var b inputBridge
			b, err = resolveBridge(roots, path, record, id)
			if err == nil {
				err = b.configure(false, closed)
			}
		}
		if err == nil {
			err = restoreSteamLaunch(path, record, id, closed)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("Steam %s — %w", id, err))
		}
	}
	return errors.Join(failures...)
}

// When the user supplied -gamestateintegration, there is no flag journal.
// Track just the optional CFG argument that we append in this case.
func recordVoiceLaunch(record, id string, before, after []byte) error {
	if hasFlagRecord(record) {
		return nil
	}
	prev, err := launchOptions(before)
	if err != nil {
		return err
	}
	next, err := launchOptions(after)
	if err != nil {
		return err
	}
	if hasVoiceExec(prev, id) || !strings.HasSuffix(next, voiceExec(id)) {
		return nil
	}
	c := optionChange{Before: prev, After: next, Existed: true}
	if _, err = undoLaunchChange(after, id, c, true); err != nil {
		return err
	}
	if prior, err := readLaunchChange(record + ".voice"); !os.IsNotExist(err) {
		if err != nil || prior != c {
			return badSteam
		}
		return nil
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return writeAtomic(record+".voice", raw)
}
