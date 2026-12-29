package audio

import (
	"context"
	"fmt"
	"github.com/gen2brain/pulse"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func connect(ctx context.Context) (*pulse.Client, error) {
	// Only the local, logged-in user's audio server. No network discovery.
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("нет XDG_RUNTIME_DIR")
	}
	return pulse.Connect(ctx, pulse.Options{Name: "MorphWheels", Server: "unix:" + filepath.Join(dir, "pulse/native")})
}
func Devices() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, e := connect(ctx)
	if e != nil {
		return e
	}
	defer c.Close()
	sinks, e := c.Sinks(ctx)
	if e != nil {
		return e
	}
	for _, s := range sinks {
		fmt.Printf("%s  -output %q\n", s.Description, s.Name)
	}
	sources, e := c.Sources(ctx)
	if e != nil {
		return e
	}
	for _, s := range sources {
		if s.MonitorOf == pulse.InvalidIndex {
			fmt.Printf("%s  -mic %q\n", s.Description, s.Name)
		}
	}
	return nil
}
func Virtual() (string, func(), error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	c, e := connect(ctx)
	if e != nil {
		return "", nil, e
	}
	var own []uint32
	cleanup := func() {
		defer c.Close()
		stop, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		for i := len(own) - 1; i >= 0; i-- {
			if err := c.UnloadModule(stop, own[i]); err != nil {
				fmt.Fprintf(os.Stderr, "Не удалось убрать модуль %d: %v\n", own[i], err)
			}
		}
	}
	fail := func(e error) (string, func(), error) { cleanup(); return "", nil, e }
	server, e := c.ServerInfo(ctx)
	if e != nil {
		return fail(e)
	}
	if !strings.Contains(strings.ToLower(server.Name), "pipewire") {
		return fail(fmt.Errorf("для -virtual нужен pipewire-pulse"))
	}
	name := fmt.Sprintf("gd_poc_%d_%d", os.Getpid(), time.Now().UnixNano()%1000000)
	for _, m := range [][2]string{
		{"module-null-sink", "sink_name=" + name + " channels=1 channel_map=mono rate=48000 sink_properties=device.description=MorphWheels_Mix"},
		{"module-remap-source", "master=" + name + ".monitor source_name=" + name + "_mic channels=1 channel_map=mono source_properties=device.description=MorphWheels_Mic"},
	} {
		i, err := c.LoadModule(ctx, m[0], m[1])
		if err != nil {
			return fail(err)
		}
		own = append(own, i)
		fmt.Printf("Temporary module %s #%d\n", m[0], i)
		time.Sleep(180 * time.Millisecond)
	}
	if _, e = c.Source(ctx, name+"_mic"); e != nil {
		return fail(e)
	}
	after, e := c.ServerInfo(ctx)
	if e != nil {
		return fail(e)
	}
	if server.DefaultSink != after.DefaultSink || server.DefaultSource != after.DefaultSource {
		return fail(fmt.Errorf("поменялись системные устройства, отменено"))
	}
	fmt.Printf("Virtual input: %s_mic   (MorphWheels_Mic)\n", name)
	return name, cleanup, nil
}
func Play(ctx context.Context, r Route, pcm []byte) error {
	if err := r.Check(); err != nil {
		return err
	}
	c, e := connect(ctx)
	if e != nil {
		return e
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	spec := pulse.SampleSpec{Rate: Rate, Channels: 1, Format: pulse.FormatS16LE}
	props := pulse.Proplist{"node.dont-fallback": "true", "node.dont-reconnect": "true"}
	var target *pulse.Sink
	if r.Output != "" {
		target, e = c.Sink(ctx, r.Output)
		if e != nil {
			return e
		}
		if target.Name != r.Output {
			return fmt.Errorf("нужен точный идентификатор выхода")
		}
	}
	w, e := c.NewPlayback(ctx, pulse.PlaybackOptions{Spec: spec, Name: "MorphWheels", Sink: r.Output, Corked: true, Flags: pulse.FlagNoMove, Properties: props, Latency: 50 * time.Millisecond})
	if e != nil {
		return e
	}
	defer w.Close()
	var mic io.Reader
	if r.Mic != "" {
		src, err := c.Source(ctx, r.Mic)
		if err != nil {
			return err
		}
		if src.Name != r.Mic || src.MonitorOf != pulse.InvalidIndex || strings.HasPrefix(src.Name, "gd_poc_") {
			return fmt.Errorf("требуется физический микрофон")
		}
		reader, err := c.NewRecord(ctx, pulse.RecordOptions{Source: r.Mic, Spec: spec, Corked: true, Flags: pulse.FlagNoMove, Properties: props, Latency: 20 * time.Millisecond})
		if err != nil {
			return err
		}
		defer reader.Close()
		if id, name := reader.Source(); id != src.Index || name != src.Name {
			return fmt.Errorf("неверный вход")
		}
		if err = reader.Cork(ctx, false); err != nil {
			return err
		}
		mic = reader
	}
	if target != nil {
		if id, name := w.Sink(); id != target.Index || name != target.Name {
			return fmt.Errorf("аудиовыход изменился")
		}
	}
	if e = w.Cork(ctx, false); e != nil {
		return e
	}
	if e = send(ctx, pcm, mic, w); e != nil {
		return e
	}
	return w.Drain(ctx)
}

func PickOutput() (string, error) { return "", fmt.Errorf("use -devices and -output on Linux") }

func List() ([]Endpoint, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, e := connect(ctx)
	if e != nil {
		return nil, e
	}
	defer c.Close()
	var rows []Endpoint
	ss, e := c.Sinks(ctx)
	if e != nil {
		return nil, e
	}
	for _, d := range ss {
		rows = append(rows, Endpoint{d.Name, d.Description, false})
	}
	in, e := c.Sources(ctx)
	if e != nil {
		return nil, e
	}
	for _, d := range in {
		if d.MonitorOf == pulse.InvalidIndex && !strings.HasPrefix(d.Name, "gd_poc_") {
			rows = append(rows, Endpoint{d.Name, d.Description, true})
		}
	}
	return rows, nil
}
