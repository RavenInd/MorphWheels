// MorphWheels: native, local-first wheel proof of concept.
package main

import (
	"context"
	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/board"
	"example.com/gachiduo/internal/dotakeys"
	"example.com/gachiduo/internal/render"
	"example.com/gachiduo/internal/wheel"
	"flag"
	"fmt"
	"image"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

const title = "MorphWheels 0.22.0"

type app struct {
	live
	packs          []*board.Pack
	bindings       dotakeys.Keys
	index          int
	route          audio.Route
	dial           map[wheel.Key]*render.Dial
	g              wheel.Gesture
	last           wheel.Key
	pending        wheel.Key
	armed          time.Time
	history        [2][4]int
	status         string
	dirty, overlay bool
	overlayFrame   *image.RGBA
	copyPhrase     bool
	onPhrase       func(wheel.Key, string) error
	cancel         context.CancelFunc
	serial         int
	done           chan result
	wg             sync.WaitGroup
	audioMu        sync.Mutex
}
type result struct {
	id  int
	err error
}

func (a *app) init() {
	a.last = wheel.Team
	a.status = "Зажми, наведи и отпусти.   F12 — случайный звук.   Esc — стоп."
	a.dial = make(map[wheel.Key]*render.Dial)
	for k := wheel.All; k <= wheel.Sound; k++ {
		a.dial[k] = render.New(k, a.pack().Labels(k))
	}
	if a.overlay {
		a.dial[wheel.Team].Hint = a.bindings.Hint("team")
		a.dial[wheel.All].Hint = a.bindings.Hint("all")
		a.dial[wheel.Sound].Hint = a.bindings.Hint("voice")
	}
	a.dirty = true
}
func (a *app) pack() *board.Pack { return a.packs[a.index] }
func (a *app) swap() {
	if a.g.Active == 0 && a.pending == 0 && len(a.packs) > 1 {
		a.stop()
		a.index = 1 - a.index
		a.init()
	}
}
func (a *app) stop() { a.stopFor("stop") }
func (a *app) stopFor(reason string) {
	if a.clip.Route != "" {
		a.clip.CancelReason = reason
	}
	a.releaseVoice("cancelled", nil)
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
		a.serial++
		a.status = "Остановлено"
		a.dirty = true
	}
}
func (a *app) abort() { a.abortFor("stop") }
func (a *app) abortFor(reason string) {
	if a.st != nil {
		a.trigger = ""
		a.voiceHold = voiceAvailable
		a.wheelMic = nil
		a.quickMode = false
		a.g = wheel.Gesture{}
		a.dirty = true
	}
	if a.pending != 0 {
		a.pending = 0
		a.status = "Отменено"
		a.dirty = true
	}
	if a.g.Active != 0 {
		a.g.Cancel()
		a.status = "Отменено"
		a.dirty = true
	}
	a.stopFor(reason)
}
func (a *app) down(k wheel.Key, p wheel.Point) {
	a.pending = 0
	a.g.Down(k, len(a.dial[k].Labels), float64(a.diameter()), p, time.Now(), true)
	if a.g.Active != 0 {
		a.last = k
		a.status = "Отпусти над сектором для выбора.   В центре — отмена."
	} else {
		a.status = "Отменено"
	}
	a.dirty = true
}
func (a *app) move(p wheel.Point) {
	prev, sel := a.g.Active, a.g.Selected
	a.g.Move(p, time.Now(), true)
	if a.g.Active != prev {
		if a.st != nil {
			a.trigger = ""
			a.g = wheel.Gesture{}
		}
		a.wheelMic = nil
		a.status = "Время вышло. Отпусти клавишу."
		a.dirty = true
	}
	if sel != a.g.Selected {
		a.dirty = true
	}
}
func (a *app) up(k wheel.Key, p wheel.Point, eligible bool) {
	was := a.g.Active
	sel := a.g.Up(k, p, time.Now(), eligible)
	if was != k {
		if was != 0 && a.g.Active == 0 {
			a.dirty = true
			a.status = "Отменено"
		}
		return
	}
	a.dirty = true
	if sel == 0 {
		a.status = "Отменено"
		return
	}
	a.commit(k, sel)
}

// randomSlot excludes the previous slot without retries, even for two items.
func randomSlot(n, prev int) int {
	if n < 1 || n > 10 {
		return 0
	}
	if n == 1 || prev < 1 || prev > n {
		return 1 + rand.IntN(n)
	}
	x := 1 + rand.IntN(n-1)
	if x >= prev {
		x++
	}
	return x
}
func (a *app) quick(k wheel.Key, down bool) {
	if a.overlay || (k != wheel.Team && k != wheel.Sound) {
		return
	}
	if a.g.Active != 0 || (a.pending != 0 && a.pending != k) {
		a.abort()
		return
	}
	if down {
		if a.pending == 0 {
			a.pending = k
			a.armed = time.Now()
		}
		return
	}
	if a.pending != k {
		return
	}
	a.pending = 0
	if time.Since(a.armed) >= wheel.Timeout {
		return
	}
	a.commit(k, randomSlot(len(a.dial[k].Labels), a.history[a.index][k]))
}
func (a *app) commit(k wheel.Key, sel int) {
	if a.st != nil {
		a.perform(k, sel)
		return
	}
	a.history[a.index][k] = sel
	a.last = k
	a.dirty = true
	label := a.dial[k].Labels[sel-1]
	if k != wheel.Sound {
		channel := "Команда"
		if k == wheel.All {
			channel = "Все"
		}
		a.status = channel + " · " + label
		if a.overlay && a.onPhrase != nil {
			if err := a.onPhrase(k, label); err != nil {
				fmt.Println("[TEXT_ERROR]", err)
			} else {
				fmt.Println("[COPIED]", channel)
			}
		} else {
			fmt.Println("[Локально]", a.status)
		}
		return
	}
	a.stop()
	a.serial++
	id := a.serial
	ctx, cancel := context.WithTimeout(context.Background(), 17*time.Second)
	a.cancel = cancel
	clip := a.pack().Voice[sel-1]
	a.status = fmt.Sprintf("Звук · %s   /   %.2f с    Esc — стоп", clip.Name, clip.Seconds())
	fmt.Println(a.status)
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer cancel()
		a.audioMu.Lock()
		defer a.audioMu.Unlock()
		if ctx.Err() != nil {
			return
		}
		e := audio.Play(ctx, a.route, clip.PCM)
		select {
		case a.done <- result{id, e}:
		default:
		}
	}()
}
func (a *app) poll() {
	a.refreshVoiceNotice(time.Now())
	for {
		select {
		case r := <-a.done:
			if r.id != a.serial {
				continue
			}
			a.cancel = nil
			a.releaseVoice("complete", r.err)
			if r.err != nil {
				a.status = "Ошибка звука · " + r.err.Error()
				fmt.Fprintln(os.Stderr, a.status)
			} else {
				a.status = "Воспроизведение завершено"
			}
			a.dirty = true
		default:
			return
		}
	}
}
func (a *app) draw() *image.RGBA {
	a.dirty = false
	if a.overlay {
		if a.voiceHold != voiceAvailable {
			title, subtitle := a.voiceHold.caption(a.st.english())
			a.overlayFrame = render.VoiceNotice(a.overlayFrame, a.diameter(), title, subtitle, a.voiceHold == voiceReadyAgain)
			return a.overlayFrame
		}
		if a.g.Active == 0 {
			return nil
		}
		start := time.Now()
		a.overlayFrame = a.dial[a.last].FrameInto(a.overlayFrame, a.g.Selected, true)
		if a.st != nil {
			a.st.drawStats.add(time.Since(start))
		}
		return a.overlayFrame
	}
	return render.Screen(a.dial[a.last], a.g.Selected, a.g.Active != 0, a.pack().Role, a.status)
}
func (a *app) diameter() int {
	if a.overlay && a.active != nil && a.active.lib.Options.WheelSize > 0 {
		return a.active.lib.Options.WheelSize
	}
	return render.Size
}
func (a *app) size() (int, int) {
	if a.overlay {
		return a.diameter(), a.diameter()
	}
	return render.Width, render.Height
}
func (a *app) point(x, y int) wheel.Point {
	if a.overlay {
		return wheel.Point{X: float64(x - a.diameter()/2), Y: float64(y - a.diameter()/2)}
	}
	return wheel.Point{X: float64(x - render.Width/2), Y: float64(y - render.CenterY)}
}
func (a *app) test() error {
	for _, pack := range a.packs {
		for k := wheel.All; k <= wheel.Sound; k++ {
			n := len(pack.Labels(k))
			for i := 0; i < n; i++ {
				now := time.Now()
				var g wheel.Gesture
				theta := float64(i) * 2 * math.Pi / float64(n)
				p := wheel.Point{X: 210 * math.Sin(theta), Y: -210 * math.Cos(theta)}
				g.Down(k, n, 640, wheel.Point{}, now, true)
				g.Move(p, now, true)
				if g.Selected != i+1 || g.Up(k, p, now, true) != i+1 || g.Up(k, p, now, true) != 0 {
					return fmt.Errorf("gesture failure")
				}
			}
			fmt.Printf("PASS %s channel %d: %d elements\n", pack.Role, k, n)
		}
	}
	lib, err := defaults()
	if err != nil {
		return err
	}
	if _, err = compile(lib); err != nil {
		return err
	}
	wheels, clips := 0, 0
	for _, p := range lib.Packs {
		wheels += len(p.Wheels)
		for _, r := range p.Wheels {
			if r.Kind == "sound" {
				clips += len(r.Items)
			}
		}
	}
	fmt.Printf("PASS built-in library: %d packs, %d wheels, %d clips\n", len(lib.Packs), wheels, clips)
	masters, err := masterCatalog()
	if err != nil {
		return err
	}
	for _, p := range masters {
		if _, err = validProfile(p); err != nil {
			return err
		}
	}
	fmt.Println("PASS optional masters: 2 packs, 20 clips")
	fmt.Println("PASS offline. No OS input or playback.")
	return nil
}
func writePNG(path string, m *image.RGBA) error {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	e = png.Encode(f, m)
	if err := f.Close(); err != nil && e == nil {
		e = err
	}
	return e
}
func run() error {
	watch := flag.Bool("watch-dota", false, "watch for Dota launches on Windows")
	play := flag.Bool("play-dota", false, "start Dota 2 with Game State Integration")
	join := flag.Bool("join-dota", false, "join an existing Dota session")
	background := flag.Bool("background", false, "start in background")
	webOnly := flag.Bool("web-only", false, "run the editor without OS integration")
	legacy := flag.Bool("legacy", false, "legacy CLI mode")
	keyFile := flag.String("dota-keys", "", "explicit path to dotakeys_personal.lst")
	checkKeys := flag.Bool("check-keys", false, "report saved Dota hotkeys and exit")
	remove := flag.Bool("uninstall", false, "remove per-user Windows app")
	wizard := flag.String("wizard", "", "Windows setup wizard")
	role := flag.String("pack", "black", "black or white")
	team := flag.String("team", "", "team .md")
	all := flag.String("all", "", "all .md")
	voice := flag.String("voice", "", "folder with 1-10 WAV/MP3 files")
	copyPhrase := flag.Bool("copy", false, "Windows overlay: copy selected phrase to clipboard on release")
	mode := bindLaunch(flag.CommandLine, runtime.GOOS)
	devices := flag.Bool("devices", false, "list audio devices and exit")
	virtual := flag.Bool("virtual", false, "temporary PipeWire virtual microphone (Linux only)")
	var route audio.Route
	flag.StringVar(&route.Output, "output", "", "dedicated playback ID, sink name or choose (Windows)")
	flag.StringVar(&route.Mic, "mic", "", "explicit microphone ID to mix during a clip, requires a separate output")
	test := flag.Bool("selftest", false, "offline pack and gesture test")
	snapshot := flag.String("snapshot", "", "export trainer frame to a new PNG")
	slot := flag.Int("slot", 1, "selected slot for snapshot")
	mix := flag.String("mix-demo", "", "write two pre-recorded clips mixed at 50% each to a new WAV")
	root := flag.String("data", "", "folder containing packs/ and examples/")
	flag.Parse()
	if flag.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flag.Arg(0))
	}
	if *watch || *play || *join {
		if runtime.GOOS != "windows" || flag.NFlag() != 1 {
			return fmt.Errorf("Используй отдельный режим запуска в Windows")
		}
		if *watch {
			return watchDota()
		}
	}
	if !*legacy && *wizard == "" && !*remove && !*checkKeys && !*devices && !*test && *snapshot == "" && *mix == "" && !mode.trainer {
		if !*webOnly && *keyFile == "" && removingInstalledClient() {
			return nil
		}
		ctx, done := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer done()
		return runStudio(ctx, *background || *join, *webOnly, *keyFile, *play, *join)
	}
	if *wizard != "" || *remove {
		if flag.NFlag() != 1 {
			return fmt.Errorf("Используй только один режим установки")
		}
		return installation(*remove, *wizard)
	}
	if *checkKeys {
		keys, e := dotakeys.Detect(*keyFile)
		dotakeys.Report(os.Stdout, keys, e)
		return e
	}
	if *devices {
		return audio.Devices()
	}
	if *role != "black" && *role != "white" {
		return fmt.Errorf("pack must be black or white")
	}
	if *root == "" {
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		*root = filepath.Dir(exe)
		if _, e = os.Stat(filepath.Join(*root, "examples")); e != nil {
			*root = "."
		}
	}
	overlay, err := mode.useOverlay(flag.CommandLine, *snapshot != "")
	if err != nil {
		return err
	}
	if *copyPhrase && (runtime.GOOS != "windows" || !overlay) {
		return fmt.Errorf("-copy requires the Windows overlay")
	}
	a := &app{overlay: overlay, copyPhrase: *copyPhrase, done: make(chan result, 16)}
	order := []string{"black", "white"}
	if *role == "white" {
		order[0], order[1] = order[1], order[0]
	}
	for _, id := range order {
		t, g, v := *team, *all, *voice
		if t == "" {
			t = filepath.Join(*root, "examples", id+".md")
		}
		if g == "" {
			g = filepath.Join(*root, "examples", id+".md")
		}
		if v == "" {
			v = filepath.Join(*root, "packs", id, "audio")
		}
		p, e := board.Load(id, t, g, v)
		if e != nil {
			return e
		}
		a.packs = append(a.packs, p)
	}
	if *test {
		return a.test()
	}
	if *mix != "" {
		x, y := a.packs[0].Voice[0].PCM, a.packs[1].Voice[0].PCM
		b := make([]byte, max(len(x), len(y)))
		audio.Mix(b, x, y)
		f, e := os.OpenFile(*mix, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		_, e = f.Write(audio.Wave(b))
		if err := f.Close(); err != nil && e == nil {
			e = err
		}
		return e
	}
	if a.overlay {
		keys, e := dotakeys.Detect(*keyFile)
		dotakeys.Report(os.Stdout, keys, e)
		a.bindings = keys
	}
	a.init()
	if *snapshot != "" {
		if *slot < 0 || *slot > len(a.pack().Team) {
			return fmt.Errorf("invalid slot")
		}
		a.down(wheel.Team, wheel.Point{})
		a.g.Selected = *slot
		return writePNG(*snapshot, a.draw())
	}
	if route.Output == "choose" {
		if route.Mic != "" || *virtual {
			return fmt.Errorf("choose does not accept -mic or -virtual")
		}
		id, e := audio.PickOutput()
		if e != nil {
			return e
		}
		route.Output = id
	}
	ctx, done := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer done()
	if *virtual {
		if route.Output != "" {
			return fmt.Errorf("use either -virtual or -output")
		}
		out, cleanup, e := audio.Virtual()
		if e != nil {
			return e
		}
		defer cleanup()
		route.Output = out
	}
	if route.Mic != "" && strings.TrimSpace(route.Mic) == "" {
		return fmt.Errorf("invalid mic")
	}
	if route.Mic != "" {
		fmt.Println("MIC ON DURING CLIPS ONLY")
	}
	if e := route.Check(); e != nil {
		return e
	}
	a.route = route
	defer func() { a.abort(); a.wg.Wait() }()
	if a.overlay {
		fmt.Println("MorphWheels 0.22.0 | DOTA 2 OVERLAY |", a.pack().Role)
	} else {
		fmt.Println("MorphWheels 0.22.0 | TRAINER | Local window only")
	}
	fmt.Println("F8 / F10 / F11   Esc: cancel   Ctrl+C: exit. No chat or PTT automation.")
	return native(ctx, a)
}
func main() {
	runtime.LockOSThread()
	if policyWorker != nil && len(os.Args) == 2 && os.Args[1] == policyArg {
		policyWorker()
		return
	}
	if nativeClient() {
		if e := runPanel(); e != nil {
			fatalNotice(e.Error())
			os.Exit(1)
		}
		return
	}
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, "MorphWheels:", e)
		if runtime.GOOS == "windows" || len(os.Args) == 1 {
			fatalNotice(e.Error())
		}
		os.Exit(1)
	}
}
