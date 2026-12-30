package main

import (
	"embed"
	"encoding/binary"
	"errors"
	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/board"
	"example.com/gachiduo/internal/render"
	"example.com/gachiduo/internal/wheel"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const version = "0.22.0"
const maxLibrary = 96 << 20
const maxWheels = 5

//go:embed examples/*.md packs/*/audio/*.wav packs/*/pack.json packs/*/reactions/*.wav masters/*.md masters/*/*.wav
var builtins embed.FS

type Entry struct {
	Label, Text string
	Sound       []byte `json:",omitempty"`
	Gain        int
	Clip        *clipRef `json:",omitempty"`
}
type Ring struct {
	Name, Kind, Key, Random string
	Enabled                 bool
	Items                   []Entry
}
type Profile struct {
	Name    string
	Wheels  []Ring
	StockID string `json:",omitempty"`
}
type Preferences struct {
	Pepper bool
	// Negative flags keep defaults on in existing libraries.
	ManualSession, MuteHeadphones                             bool
	SessionMic, Headphones                                    string
	Language                                                  string
	InputConfirmed, InputPreset                               bool
	Direct                                                    bool
	CaptureID                                                 string
	WheelSize                                                 int
	GameSetup, DefaultTeam, DefaultAll                        bool
	Output, Mic, Monitor, VoiceKey, TeamKey, AllKey, TextMode string
	Volume, Before, After, Interval                           int
	AutoPTT, LocalPTT, Autostart, Virtual                     bool
}
type Library struct {
	Version, Revision, Active int
	Packs                     []Profile
	RolePackNames             bool
	StockVersion              int
	Options                   Preferences
	Stock                     []stockSlot `json:",omitempty"`
	hidden                    []stockSlot
	fromSlots                 bool
	retiredStock              bool // An obsolete slot was removed while decoding a v2 file.
}
type mapping struct {
	index  int
	random bool
}
type session struct {
	lib       Library
	shortcuts map[string]mapping
}

func (s *session) wheels() []Ring { return s.lib.Packs[s.lib.Active].Wheels }
func (r Ring) channel() wheel.Key {
	switch r.Kind {
	case "team":
		return wheel.Team
	case "all":
		return wheel.All
	case "sound":
		return wheel.Sound
	}
	return 0
}
func (r Ring) labels() []string {
	ls := make([]string, len(r.Items))
	for i, v := range r.Items {
		ls[i] = v.Label
		if ls[i] == "" {
			ls[i] = v.Text
		}
	}
	return ls
}

// Short display labels for the bundled phrases from pre-MorphWheels
// libraries. Keep the original message and every user-defined label.
var stockLabels = func() map[string]string {
	m := map[string]string{}
	for _, id := range []string{"examples/black", "examples/white", "masters/black", "masters/white"} {
		data, _ := builtins.ReadFile(id + ".md")
		lines, _ := board.Text(data)
		names := []string{"Линия", "Отвод", "Стаки", "Варды", "Смок", "Под вышку", "Спасение", "Выкуп", "Рошан", "GG"}
		if strings.HasSuffix(id, "/white") {
			names[0] = "Крип"
			names[6] = "Спасибо"
		}
		for i, v := range lines {
			if i < len(names) {
				m[v] = names[i]
			}
		}
	}
	return m
}()

// Preserve explicit preferences and existing routes on upgrade. The old
// untouched profile used local text with GameSetup and InputConfirmed unset.
func inputDefaults(o *Preferences) {
	o.TextMode = "send"
	o.AutoPTT = true
	o.DefaultTeam = o.TeamKey == ""
	o.DefaultAll = o.AllKey == ""
	if !o.Virtual && o.Output == "" && !o.Direct {
		// The NixOS wrapper ships the scoped PipeWire helper alongside the binary.
		o.Direct = defaultPipeWire()
	}
	o.LocalPTT = !o.Direct && !o.Virtual && o.Output == ""
	o.InputPreset = true
}
func activePreset(o Preferences) bool {
	return o.InputPreset && o.AutoPTT && o.TextMode == "send"
}

const (
	supportPack = "Саппорт"
	corePack    = "Кор"
)

func defaults() (Library, error) {
	l := Library{Version: 1, Revision: 1, RolePackNames: true, StockVersion: stockVersion, Options: Preferences{WheelSize: render.DefaultDiameter, Volume: 80, Before: 250, After: 300, Interval: 1200}}
	inputDefaults(&l.Options)
	for _, id := range []string{"black", "white"} {
		p, err := rolePack(id, false)
		if err != nil {
			return l, err
		}
		l.Packs = append(l.Packs, p)
	}
	p, e := readStockPack("matchday")
	if e != nil {
		return l, e
	}
	p.StockID = "matchday"
	l.Packs = append(l.Packs, p)
	return l, nil
}

func rolePack(id string, master bool) (Profile, error) {
	base := "examples"
	if master {
		base = "masters"
	}
	md, e := builtins.ReadFile(base + "/" + id + ".md")
	if e != nil {
		return Profile{}, e
	}
	lines, e := board.Text(md)
	if e != nil {
		return Profile{}, e
	}
	p := Profile{Name: map[string]string{"black": supportPack, "white": corePack}[id]}
	path := "packs/" + id + "/audio"
	p.StockID = map[string]string{"black": "support", "white": "core"}[id]
	if master {
		p.StockID = "master-" + id
		p.Name = map[string]string{"black": "Чёрный Мастер", "white": "Белый Мастер"}[id]
		path = "masters/" + id
	}
	team := Ring{Name: "Чат союзников", Kind: "team", Key: "F10", Random: "F9", Enabled: true}
	for _, v := range lines {
		team.Items = append(team.Items, Entry{Text: v, Label: stockLabels[v], Gain: 100})
	}
	all := team
	all.Items = append([]Entry(nil), team.Items...)
	all.Name = "Общий чат"
	all.Kind = "all"
	all.Key = "F8"
	all.Random = ""
	voice := Ring{Name: "Голосовые фразы", Kind: "sound", Key: "F11", Random: "F12", Enabled: true}
	for _, label := range team.Items {
		title := label.Label
		if title == "Варды" {
			title = "Обзор"
		}
		if master && id == "white" {
			switch len(voice.Items) {
			case 0:
				title = "Линия"
			case 6:
				title = "Спасение"
			}
		}
		voice.Items = append(voice.Items, Entry{Label: title, Gain: 100})
	}
	if e := fillStockAudio(path, &voice); e != nil {
		return Profile{}, e
	}
	p.Wheels = []Ring{team, voice, all}
	return p, nil
}

var shortcutRE = regexp.MustCompile(`^(CTRL\+)?(ALT\+)?(SHIFT\+)?(F([1-9]|1[0-9]|2[0-4])|[A-Z0-9]|MOUSE[45]|SPACE|TAB|ENTER|UP|DOWN|LEFT|RIGHT|HOME|END|INSERT|DEL|PGUP|PGDN|BACKSPACE|NUM[0-9])$`)

func validHot(k string) bool {
	if !shortcutRE.MatchString(k) {
		return false
	}
	switch k {
	case "ALT+F4", "ALT+TAB", "CTRL+ALT+DEL", "CTRL+V", "CTRL+C", "CTRL+SHIFT+ESC":
		return false
	}
	return true
}
func clean(s string, n int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= n && !strings.ContainsAny(s, "\u2028\u2029") && strings.IndexFunc(s, unicode.IsControl) < 0
}
func validProfile(p Profile) (map[string]mapping, error) {
	return validateWheels(p, maxWheels)
}

func validateWheels(p Profile, limit int) (map[string]mapping, error) {
	keys := map[string]mapping{}
	if len(p.Wheels) > limit {
		return nil, errors.New("В одном паке может быть до 5 колёс")
	}
	if strings.TrimSpace(p.Name) == "" || !clean(p.Name, 58) {
		return nil, errors.New("Проверь название пака")
	}
	for i, r := range p.Wheels {
		if r.channel() == 0 || strings.TrimSpace(r.Name) == "" || !clean(r.Name, 58) || len(r.Items) < 1 || len(r.Items) > 10 {
			return nil, fmt.Errorf("Колесо %d · нужны название, тип и 1–10 элементов", i+1)
		}
		if r.Enabled && r.Key == "" && r.Random == "" {
			return nil, fmt.Errorf("«%s» · назначь клавишу вызова или случайного выбора", r.Name)
		}
		for j, k := range []string{r.Key, r.Random} {
			if k == "" {
				continue
			}
			if !validHot(k) {
				return nil, fmt.Errorf("«%s» · выбери доступную клавишу", r.Name)
			}
			if !r.Enabled {
				continue
			}
			if prior, ok := keys[k]; ok {
				return nil, fmt.Errorf("%s уже назначена на «%s»", k, p.Wheels[prior.index].Name)
			}
			keys[k] = mapping{i, j == 1}
		}
		for j, it := range r.Items {
			bad := it.Clip != nil || it.Gain < 0 || it.Gain > 100 || !clean(it.Label, 64) || !clean(it.Text, 512)
			if r.Kind == "sound" {
				if len(it.Sound) > 960044 || len(it.Sound) <= 44 || strings.TrimSpace(it.Label) == "" || it.Text != "" {
					bad = true
				} else {
					if !audio.CanonicalWave(it.Sound) {
						bad = true
					}
				}
			} else if len(it.Sound) != 0 || strings.TrimSpace(it.Text) == "" {
				bad = true
			}
			if bad {
				return nil, fmt.Errorf("«%s» · проверь элемент %d, лимиты текста и формат аудио", r.Name, j+1)
			}
		}
	}
	return keys, nil
}

// Validate the entire endpoint and direction before passing a GUID to the helper.
var micEndpoint = regexp.MustCompile(`(?i)^\{0\.0\.1\.00000000\}\.\{[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}\}$`)
var speakerEndpoint = regexp.MustCompile(`(?i)^\{0\.0\.0\.00000000\}\.\{[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}\}$`)

func compile(l Library) (*session, error) {
	return compileExisting(l, nil)
}

// Old libraries allowed 32 wheels. Keep their bindings working without
// allowing new oversized packs or growth of a grandfathered pack.
func compileExisting(l Library, previous []Profile) (*session, error) {
	if l.Version != 1 || len(l.Packs) > maxProfiles || personalCount(l.Packs) > 32 || l.Active < 0 || l.Active >= len(l.Packs) {
		return nil, errors.New("Версия или список паков не поддерживается")
	}
	if l.Options.WheelSize == 0 {
		l.Options.WheelSize = render.DefaultDiameter
	}
	o := l.Options
	if o.Language != "" && o.Language != "ru" && o.Language != "en" {
		return nil, errors.New("Unsupported language")
	}
	if o.WheelSize < render.MinDiameter || o.WheelSize > render.MaxDiameter || o.WheelSize%render.Step != 0 {
		return nil, errors.New("Выбери размер колеса от 480 до 800 с шагом 16")
	}
	if o.Volume < 0 || o.Volume > 100 || o.Before < 0 || o.Before > 1500 || o.After < 0 || o.After > 1500 || o.Interval < 0 || o.Interval > 30000 {
		return nil, errors.New("Недопустимая громкость или задержка")
	}
	if o.TextMode != "copy" && o.TextMode != "local" && o.TextMode != "send" {
		return nil, errors.New("Неизвестный режим чата")
	}
	if o.SessionMic != "" && !micEndpoint.MatchString(o.SessionMic) || o.Headphones != "" && !speakerEndpoint.MatchString(o.Headphones) {
		return nil, fmt.Errorf("Проверь выбор микрофона и наушников")
	}
	if o.Direct && (o.Virtual || o.Mic != "" || o.Output != "" || o.LocalPTT || o.Monitor != "") {
		return nil, errors.New("Прямой режим использует только вход игры")
	}
	if o.CaptureID != "" && (!o.Direct || !captureID.MatchString(o.CaptureID)) {
		return nil, errors.New("Проверь выбранный вход")
	}
	if o.Virtual && o.Output != "" || o.Mic != "" && (o.Mic == o.Output || o.Output == "" && !o.Virtual) || o.Monitor != "" && (o.Monitor == o.Output || o.Output == "" && !o.Virtual) {
		return nil, errors.New("Для микса и мониторинга выбери отдельный виртуальный выход")
	}
	if o.LocalPTT && (!o.AutoPTT || o.Output != "" || o.Virtual) {
		return nil, errors.New("Локальная проверка PTT несовместима с этим выходом")
	}
	if o.AutoPTT && !o.Direct && !o.Virtual && o.Output == "" && !o.LocalPTT {
		return nil, errors.New("Выбери виртуальный выход или разреши локальную проверку в разделе «Чат и PTT»")
	}
	for _, k := range []string{o.VoiceKey, o.TeamKey, o.AllKey} {
		if k != "" && !validHot(k) {
			return nil, errors.New("Недопустимая клавиша Dota 2")
		}
	}
	for _, v := range []string{o.Mic, o.Output, o.Monitor} {
		if !clean(v, 512) {
			return nil, errors.New("Недопустимый ID устройства")
		}
	}
	s := &session{lib: l}
	names := map[string]bool{}
	for i, p := range l.Packs {
		name := strings.ToLower(strings.TrimSpace(p.Name))
		if names[name] {
			return nil, fmt.Errorf("Повторяется название пака «%s»", p.Name)
		}
		names[name] = true
		limit := maxWheels
		if len(p.Wheels) > limit {
			for _, old := range previous {
				if strings.EqualFold(strings.TrimSpace(old.Name), strings.TrimSpace(p.Name)) {
					limit = min(32, max(maxWheels, len(old.Wheels)))
					break
				}
			}
		}
		keys, e := validateWheels(p, limit)
		if e != nil {
			return nil, e
		}
		if i == l.Active {
			s.shortcuts = keys
		}
	}
	return s, nil
}

// A missing primary may be the result of a crash during recovery. Only
// initialize defaults when neither generation exists. Read-only callers
// (including the Windows launch preflight) must not rotate the backup.
func loadLibrary(file string) (*session, error) {
	s, err := readLibraryFile(file)
	if !os.IsNotExist(err) {
		return s, err
	}
	s, err = readLibraryFile(file + ".bak")
	if os.IsNotExist(err) {
		l, e := defaults()
		if e != nil {
			return nil, e
		}
		return compile(l)
	}
	return s, err
}

// Never fall back while inspecting a particular generation.
func readLibraryFile(file string) (*session, error) {
	st, err := os.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errLibraryPath
	}
	f, e := os.Open(file)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	l, e := readLibraryJSON(f, false)
	if e != nil {
		return nil, e
	}
	return prepareDisk(l)
}

// Use the same format validation for startup, setup and backup rotation.
func prepareDisk(l Library) (*session, error) {
	var e error
	if l.Version == diskVersion {
		l, e = expandLibrary(l)
		if e != nil {
			return nil, e
		}
	} else if l.Version == 1 {
		if l.StockVersion > 1 || l.StockVersion < 0 || len(l.Stock) > 0 {
			return nil, errSlots
		}
		// Only disk slots can confer ownership. Ignore IDs in untrusted old files.
		for i := range l.Packs {
			l.Packs[i].StockID = ""
		}
	}
	return prepareLibrary(l)
}

func prepareLibrary(l Library) (*session, error) {
	// A title alone is never proof of origin. Only upgradeStock may rename a verified original.
	if !l.Options.GameSetup && !l.Options.InputConfirmed && !l.Options.InputPreset && l.Options.TextMode == "local" && !l.Options.AutoPTT && !l.Options.LocalPTT {
		inputDefaults(&l.Options)
	}
	if !l.Options.InputConfirmed && !activePreset(l.Options) {
		if l.Options.TextMode == "send" {
			l.Options.TextMode = "copy"
		}
		l.Options.AutoPTT = false
		l.Options.LocalPTT = false
	}
	for _, p := range l.Packs {
		for _, r := range p.Wheels {
			if r.Kind != "sound" && l.StockVersion == 0 && !l.fromSlots {
				for j, v := range r.Items {
					if v.Label == "" {
						r.Items[j].Label = stockLabels[v.Text]
					}
				}
			}
		}
	}
	return compileExisting(l, l.Packs)
}
func writeAtomic(file string, b []byte) error {
	return atomicWrite(file, func(f *os.File) error { _, e := f.Write(b); return e })
}
func atomicWrite(file string, write func(*os.File) error) error {
	tmp, err := stageWrite(file, write)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	return os.Rename(tmp, file)
}

// Return a closed, synced sibling. The caller owns cleanup until publication.
func stageWrite(file string, write func(*os.File) error) (string, error) {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".gd-*")
	if err != nil {
		return "", err
	}
	err = write(f)
	if err == nil {
		err = f.Sync()
	}
	if c := f.Close(); err == nil {
		err = c
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
func saveLibrary(file string, l Library) error {
	return persistLibrary(file, l, true)
}
func persistLibrary(file string, l Library, rotate bool) error {
	if l.fromSlots && l.StockVersion == 0 {
		var err error
		l, err = personalOnly(l)
		if err != nil {
			return err
		}
	} else if l.StockVersion == stockVersion {
		var err error
		l, err = compactLibrary(l)
		if err != nil {
			return err
		}
	}
	return atomicWrite(file, func(f *os.File) error {
		if e := writeLibraryJSON(f, l); e != nil {
			return e
		}
		if rotate {
			return backupLibrary(file)
		}
		return nil
	})
}
func gain(raw []byte, percent int) []byte {
	if percent == 100 {
		return raw
	}
	data := make([]byte, len(raw))
	for i := 0; i+1 < len(raw); i += 2 {
		x := int(int16(binary.LittleEndian.Uint16(raw[i:])))
		binary.LittleEndian.PutUint16(data[i:], uint16(x*percent/100))
	}
	return data
}
