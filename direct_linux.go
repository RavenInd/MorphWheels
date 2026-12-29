package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"example.com/gachiduo/internal/audio"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type pwItem struct {
	ID   uint32
	Type string
	Info struct {
		Props      map[string]any
		State      string
		InputPort  uint32 `json:"input-port-id"`
		InputNode  uint32 `json:"input-node-id"`
		OutputNode uint32 `json:"output-node-id"`
	}
}

func (p pwItem) prop(k string) string {
	if v := p.Info.Props[k]; v != nil {
		return fmt.Sprint(v)
	}
	return ""
}
func (p pwItem) kind(s string) bool { return p.Type == "PipeWire:Interface:"+s }
func (p pwItem) number(k string) uint32 {
	v, _ := strconv.ParseUint(p.prop(k), 10, 32)
	return uint32(v)
}
func (p pwItem) pair() []string { return []string{fmt.Sprint(p.ID), p.prop("object.serial")} }

var noStream = errors.New("Не найден единственный активный вход Dota 2 с подключённым микрофоном")

func pwTarget(b []byte, pid string) ([]string, string, error) {
	var graph []pwItem
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if dec.Decode(&graph) != nil || pid == "" || pid == "0" {
		return nil, "", noStream
	}
	ids := map[uint32]pwItem{}
	for _, n := range graph {
		ids[n.ID] = n
	}
	var dest pwItem
	for _, n := range graph {
		if !n.kind("Node") || n.prop("media.class") != "Stream/Input/Audio" || n.Info.State != "running" {
			continue
		}
		client := ids[n.number("client.id")]
		proc, binary := n.prop("application.process.id"), n.prop("application.process.binary")
		if proc == "" {
			proc = client.prop("application.process.id")
		}
		if binary == "" {
			binary = client.prop("application.process.binary")
		}
		if proc != pid || !(strings.EqualFold(binary, "dota2") || strings.EqualFold(binary, "dota2.exe")) {
			continue
		}
		if dest.ID != 0 {
			return nil, "", noStream
		}
		dest = n
	}
	if dest.ID == 0 {
		return nil, "", noStream
	}
	args := dest.pair()
	var name string
	var mic uint32
	ports := []pwItem{}
	for _, n := range graph {
		if n.kind("Port") && n.number("node.id") == dest.ID && n.prop("port.direction") == "in" {
			if n.prop("format.dsp") != "32 bit float mono audio" {
				return nil, "", noStream
			}
			ports = append(ports, n)
		}
	}
	if len(ports) < 1 || len(ports) > 2 {
		return nil, "", noStream
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i].ID < ports[j].ID })
	for _, p := range ports {
		var link pwItem
		for _, l := range graph {
			if !l.kind("Link") || l.Info.InputNode != dest.ID || l.Info.InputPort != p.ID {
				continue
			}
			source := ids[l.Info.OutputNode]
			if link.ID != 0 || l.Info.State != "active" || !source.kind("Node") || source.prop("media.class") != "Audio/Source" || source.prop("node.virtual") == "true" || mic != 0 && mic != source.ID {
				return nil, "", noStream
			}
			mic = source.ID
			link = l
			name = source.prop("node.description")
			if name == "" {
				name = source.prop("node.name")
			}
		}
		if link.ID == 0 {
			return nil, "", noStream
		}
		args = append(args, p.pair()...)
		args = append(args, link.pair()...)
	}
	for _, v := range args {
		if n, e := strconv.ParseUint(v, 10, 64); e != nil || n == 0 {
			return nil, "", noStream
		}
	}
	return args, name, nil
}
func isDotaPID(pid string) bool {
	n, e := strconv.ParseUint(pid, 10, 32)
	if e != nil || n == 0 || strconv.FormatUint(n, 10) != pid {
		return false
	}
	p, e := os.Readlink("/proc/" + pid + "/exe")
	return e == nil && (strings.EqualFold(filepath.Base(p), "dota2") || strings.EqualFold(filepath.Base(p), "dota2.exe"))
}
func probePW(ctx context.Context, pid string) ([]string, string, error) {
	if !isDotaPID(pid) {
		return nil, "", noStream
	}
	c, cancel := context.WithTimeout(ctx, 650*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(c, "pw-dump", "-N")
	out, e := cmd.StdoutPipe()
	if e != nil {
		return nil, "", e
	}
	if e = cmd.Start(); e != nil {
		return nil, "", e
	}
	data, e := io.ReadAll(io.LimitReader(out, 16<<20))
	out.Close()
	if cmd.Wait() != nil || e != nil {
		return nil, "", errors.New("Не удалось прочитать граф PipeWire")
	}
	return pwTarget(data, pid)
}
func directStatus(_ string) directInfo {
	if _, err := voiceTool("morphvoice"); err != nil {
		return directInfo{Detail: err.Error()}
	}
	files, _ := os.ReadDir("/proc")
	for _, f := range files {
		if isDotaPID(f.Name()) {
			if _, name, e := probePW(context.Background(), f.Name()); e == nil {
				return directInfo{Name: name, Ready: true, Detail: "Найден поток записи Dota 2. Связь создаётся на время клипа."}
			}
		}
	}
	return directInfo{Detail: "Открой голосовой чат Dota 2, затем нажми «Обновить». Поиск повторится при выборе клипа."}
}

var targetRE = regexp.MustCompile(`^(0x[0-9a-fA-F]{1,16}):([1-9][0-9]{0,9}):\[[0-9]+ [0-9]+\]$`)

func prepareDirect(_ Preferences, target string) (func(context.Context, audio.Route, []byte) error, error) {
	m := targetRE.FindStringSubmatch(target)
	if m == nil || !isDotaPID(m[2]) {
		return nil, noStream
	}
	path, e := voiceTool("morphvoice")
	if e != nil {
		return nil, e
	}
	if _, e = exec.LookPath("pw-dump"); e != nil {
		return nil, e
	}
	return func(ctx context.Context, _ audio.Route, pcm []byte) error {
		var args []string
		var e error
		for i := 0; i < 4; i++ {
			args, _, e = probePW(ctx, m[2])
			if e == nil {
				break
			}
			if err := waitDelay(ctx, 60); err != nil {
				return err
			}
		}
		if e != nil {
			return e
		}
		return voiceSend(ctx, path, args, pcm)
	}, nil
}

func hyprKey(k string) string {
	switch k {
	case "MOUSE4":
		return "mouse:275"
	case "MOUSE5":
		return "mouse:276"
	case "UP", "DOWN", "LEFT", "RIGHT", "HOME", "END", "INSERT":
		return k[:1] + strings.ToLower(k[1:])
	case "DEL":
		return "Delete"
	case "PGUP":
		return "Prior"
	case "PGDN":
		return "Next"
	case "BACKSPACE":
		return "BackSpace"
	case "ENTER":
		return "Return"
	case "SPACE":
		return "space"
	case "TAB":
		return "Tab"
	}
	if len(k) == 4 && strings.HasPrefix(k, "NUM") && k[3] >= '0' && k[3] <= '9' {
		return "KP_" + k[3:]
	}
	if len(k) == 1 && strings.Contains("ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", k) {
		return strings.ToLower(k)
	}
	if len(k) > 1 && k[0] == 'F' {
		if n, e := strconv.Atoi(k[1:]); e == nil && n >= 1 && n <= 24 {
			return "F" + strconv.Itoa(n)
		}
	}
	return ""
}
func keyStateCmd(lua bool, key, state, addr string) string {
	if lua {
		return fmt.Sprintf("hl.dsp.send_key_state({ mods = \"\", key = %q, state = %q, window = %q })", key, state, "address:"+addr)
	}
	return "sendkeystate ," + key + "," + state + ",address:" + addr
}
func shortcutCmd(lua bool, mods, key, addr string) string {
	if lua {
		return fmt.Sprintf("hl.dsp.send_shortcut({ mods = %q, key = %q, window = %q })", mods, key, "address:"+addr)
	}
	return "sendshortcut " + mods + "," + key + ",address:" + addr
}
func (p *portal) dispatch(command string) error {
	conn, e := net.DialTimeout("unix", filepath.Join(p.dir, ".socket.sock"), 150*time.Millisecond)
	if e != nil {
		return e
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(300 * time.Millisecond))
	if _, e = io.WriteString(conn, "/dispatch "+command); e != nil {
		return e
	}
	var b [128]byte
	n, e := conn.Read(b[:])
	if (e != nil && e != io.EOF) || strings.TrimSpace(string(b[:n])) != "ok" {
		return errors.New("Hyprland не подтвердил действие. Проверь поддержку sendkeystate")
	}
	return nil
}
func (p *portal) pressVoice(target, key string, allowed func() bool) (func(), error) {
	m := targetRE.FindStringSubmatch(target)
	k := hyprKey(key)
	if m == nil || k == "" || p.focus() != target || !allowed() {
		return nil, errors.New("Проверь окно Dota и клавишу PTT")
	}
	event := func(state string) error { return p.dispatch(keyStateCmd(p.lua, k, state, m[1])) }
	var once sync.Once
	up := func() {
		once.Do(func() {
			if event("up") != nil {
				_ = event("up")
			}
		})
	}
	if e := event("down"); e != nil {
		up()
		return nil, e
	}
	return up, nil
}
func (p *portal) chat(target, key, text string, allowed func() bool) error {
	m := targetRE.FindStringSubmatch(target)
	if m == nil || p.focus() != target || !allowed() {
		return errors.New("Поменялось окно Dota")
	}
	mods := ""
	if strings.HasPrefix(key, "SHIFT+") {
		mods = "SHIFT"
		key = key[6:]
	}
	name := hyprKey(key)
	if name == "" || strings.HasPrefix(name, "mouse:") {
		return errors.New("Проверь клавишу чата")
	}
	if e := copyText(text); e != nil {
		return e
	}
	epoch := p.epoch.Load()
	// Use XKB keycode 55 (evdev KEY_V = 47) so Ctrl+V works under non-Latin layouts.
	steps := [][2]string{{mods, name}, {"CTRL", "code:55"}, {"", "Return"}}
	for step, v := range steps {
		if p.focus() != target || !allowed() || p.epoch.Load() != epoch || p.failed.Load() {
			return errors.New("Поменялось окно Dota")
		}
		if e := p.dispatch(shortcutCmd(p.lua, v[0], v[1], m[1])); e != nil {
			return e
		}
		if step < len(steps)-1 {
			time.Sleep(100 * time.Millisecond)
		}
	}
	return nil
}

func defaultPipeWire() bool {
	_, err := voiceTool("morphvoice")
	return err == nil
}
