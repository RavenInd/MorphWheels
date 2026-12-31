package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"example.com/gachiduo/internal/dotakeys"
)

// Keep the ordinary GSI and legacy voice journals independent. Neither the
// journal nor Steam decides which path to open or which command to execute.
type inputBridge struct {
	id, cfg, file, marker string
}

func (b inputBridge) name() string        { return "mw31_" + b.id + ".cfg" }
func (b inputBridge) commandName() string { return "mw31_input_" + b.id + ".cfg" }
func (b inputBridge) alias() string       { return "mw31_input_" + b.id }
func (b inputBridge) boot() []byte {
	return []byte("// MorphWheels input bridge v1\r\nalias " + b.alias() + ` "exec ` + b.commandName() + "\"\r\nbind \"INS\" \"" + b.alias() + "\"\r\n")
}
func (b inputBridge) bootPath() string    { return filepath.Join(b.cfg, b.name()) }
func (b inputBridge) commandPath() string { return filepath.Join(b.cfg, b.commandName()) }
func (b inputBridge) valid() bool {
	return validSteamID.MatchString(b.id) && filepath.IsAbs(b.cfg) && filepath.IsAbs(b.marker) && filepath.IsAbs(b.file)
}
func exactBridgeFile(path string, data []byte) bool {
	raw, err := readVCFG(path)
	return err == nil && bytes.Equal(raw, data)
}
func (b inputBridge) installed() bool {
	return b.valid() && exactBridgeFile(b.marker, b.boot()) && exactBridgeFile(b.bootPath(), b.boot())
}

var reservedInsert = regexp.MustCompile(`(?i)\b(?:key_)?ins(?:ert)?\b`)
var insertConflict = errors.New("Insert занята или настройки клавиш недоступны. Переподключение через Dota пропущено")
var bridgeConflict = errors.New("Проверь параметры запуска и файлы mw31 в папке cfg игры. Переподключение через Dota недоступно")

func (b inputBridge) keysFree(local string) bool {
	if !b.valid() || !filepath.IsAbs(local) {
		return false
	}
	remote := filepath.Join(local, "..", "..", "remote", "cfg")
	for _, dir := range []string{local, remote, b.cfg} {
		items, err := os.ReadDir(dir)
		if dir == remote && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return false
		}
		for _, f := range items {
			n := strings.ToLower(f.Name())
			if !(n == dotakeys.FileName || n == "autoexec.cfg" || n == "config.cfg" || strings.HasSuffix(n, ".vcfg") && strings.Contains(n, "keys")) {
				continue
			}
			data, err := readVCFG(filepath.Join(dir, f.Name()))
			if err != nil {
				return false
			}
			for _, line := range strings.Split(string(data), "\n") {
				text, _, _ := strings.Cut(line, "//")
				if (n == "autoexec.cfg" || n == "config.cfg") && (voiceKey.MatchString(text) || strings.Contains(strings.ToLower(text), b.alias()) && strings.Contains(strings.ToLower(text), "alias")) {
					return false
				}
				if !reservedInsert.MatchString(text) {
					continue
				}
				// Source can persist our own alias. Do not accept any extra commands.
				fields := strings.Fields(strings.ToLower(strings.ReplaceAll(text, `"`, " ")))
				if len(fields) == 3 && fields[0] == "bind" {
					fields = fields[1:]
				}
				if len(fields) != 2 || (fields[0] != "ins" && fields[0] != "insert" && fields[0] != "key_insert" && fields[0] != "key_ins") || fields[1] != b.alias() {
					return false
				}
			}
		}
	}
	return true
}

// Touch only one exact, unquoted pair of launch arguments. Preserve any
// extra options. The original flag journal still gets its own stricter check.
func (b inputBridge) options(data []byte, enable, owned bool) ([]byte, error) {
	if !b.valid() {
		return nil, badSteam
	}
	span, e := launchSpan(data)
	if e != nil {
		return nil, e
	}
	val := string(data[span.start:span.end])
	suffix := " +exec " + b.name()
	lower := strings.ToLower(val)
	at := strings.Index(val+" ", suffix+" ")
	next := val
	if strings.Contains(lower, b.name()) {
		if !owned || at < 0 || strings.Count(lower, b.name()) != 1 || strings.Count(val[:at], `"`)%2 != 0 {
			return nil, bridgeConflict
		}
		if !enable {
			next = val[:at] + val[at+len(suffix):]
		}
	} else if enable {
		if !span.present || val == "" || strings.Count(val, `"`)%2 != 0 {
			return nil, bridgeConflict
		}
		next += suffix
	}
	if enable && (strings.Contains(lower, "+bind") || strings.Contains(lower, "+unbind") || voiceKey.MatchString(val) || reservedInsert.MatchString(val) || len(next) > 8192 ||
		strings.Count(strings.ToLower(next), "mw31_") != 1) {
		return nil, bridgeConflict
	}
	if val == next {
		return data, nil
	}
	out := span.patch(data, next, false)
	if got, err := launchOptions(out); err != nil || got != next {
		return nil, badSteam
	}
	return out, nil
}

func (b inputBridge) configure(enable bool, closed func() bool) error {
	if !b.valid() || !closed() {
		return badSteam
	}
	_, err := os.Lstat(b.marker)
	if !enable && os.IsNotExist(err) {
		return nil
	}
	owned := exactBridgeFile(b.marker, b.boot())
	if !owned && !os.IsNotExist(err) {
		return bridgeConflict
	}
	data, err := readSteam(b.file)
	if err != nil {
		return err
	}
	next, err := b.options(data, enable, owned)
	if err != nil {
		return err
	}
	if enable {
		if _, err = os.Lstat(b.commandPath()); !os.IsNotExist(err) {
			return bridgeConflict
		}
		_, e := os.Lstat(b.bootPath())
		if !os.IsNotExist(e) && (!owned || !exactBridgeFile(b.bootPath(), b.boot())) {
			return bridgeConflict
		}
		if !owned && exclusiveFile(b.marker, b.boot()) != nil {
			return bridgeConflict
		}
		if os.IsNotExist(e) && exclusiveFile(b.bootPath(), b.boot()) != nil {
			return bridgeConflict
		}
		if !b.installed() {
			return bridgeConflict
		}
		return writeOptions(b.file, data, next, closed)
	}
	if err = writeOptions(b.file, data, next, closed); err != nil {
		return err
	}
	if !closed() {
		return badSteam
	}
	if err = cleanupVoiceCFG(b.bootPath(), b.boot()); err != nil {
		return err
	}
	return cleanupVoiceCFG(b.marker, b.boot())
}

func resolveBridge(roots []string, file, record, id string) (inputBridge, error) {
	cfg, e := dotaConfigDir(roots)
	if e != nil {
		return inputBridge{}, e
	}
	b := inputBridge{id, filepath.Dir(cfg), file, record + ".mw31"}
	if !b.valid() {
		return inputBridge{}, badSteam
	}
	return b, nil
}

func (b inputBridge) launched(args []string) bool {
	if !b.valid() {
		return false
	}
	count := 0
	for i, arg := range args {
		if voiceKey.MatchString(arg) || strings.EqualFold(arg, "+bind") || strings.EqualFold(arg, "+unbind") {
			return false
		}
		if strings.EqualFold(arg, b.name()) {
			if i < 2 || !strings.EqualFold(args[i-1], "+exec") {
				return false
			}
			count++
		}
	}
	return count == 1
}
