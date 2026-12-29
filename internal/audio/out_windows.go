package audio

import (
	"bufio"
	"context"
	"fmt"
	"github.com/gen2brain/wasapi"
	"io"
	"os"
)

func Devices() error {
	for _, f := range []wasapi.Flow{wasapi.Render, wasapi.Capture} {
		ds, e := wasapi.Devices(f, wasapi.StateActive)
		if e != nil {
			return e
		}
		prefix := "-output"
		if f == wasapi.Capture {
			prefix = "-mic"
		}
		for _, d := range ds {
			fmt.Printf("%s  %s  %q\n", d.Name, prefix, d.ID)
		}
	}
	return nil
}
func Virtual() (string, func(), error) {
	return "", nil, fmt.Errorf("Windows: нужен установленный кабель, выбери выход через -devices и -output")
}
func Play(ctx context.Context, r Route, pcm []byte) error {
	if err := r.Check(); err != nil {
		return err
	}
	cfg := wasapi.Config{Rate: Rate, Channels: 1, Format: wasapi.S16}
	w, err := wasapi.OpenPlayback(r.Output, cfg)
	if err != nil {
		return err
	}
	defer w.Close()
	end := context.AfterFunc(ctx, func() { w.Close() })
	defer end()
	var mic io.Reader
	if r.Mic != "" {
		c, e := wasapi.OpenCapture(r.Mic, cfg)
		if e != nil {
			return e
		}
		defer c.Close()
		stop := context.AfterFunc(ctx, func() { c.Close() })
		defer stop()
		mic = c
	}
	if err = send(ctx, pcm, mic, w); err != nil {
		return err
	}
	return w.Drain()
}

func PickOutput() (string, error) {
	ds, err := wasapi.Devices(wasapi.Render, wasapi.StateActive)
	if err != nil {
		return "", err
	}
	ids := make([]string, len(ds))
	fmt.Println("F11 playback device / 0 = default playback (local)")
	for i, d := range ds {
		ids[i] = d.ID
		fmt.Printf("%2d  %s\n", i+1, d.Name)
	}
	fmt.Println("For a virtual cable, select its playback end here and its recording end in Dota.")
	fmt.Print("Output number > ")
	line, e := bufio.NewReader(os.Stdin).ReadString('\n')
	if e != nil {
		return "", e
	}
	id, e := chooseOutput(line, ids)
	if e != nil {
		return "", e
	}
	return id, nil
}

func List() ([]Endpoint, error) {
	var rows []Endpoint
	for _, f := range []wasapi.Flow{wasapi.Render, wasapi.Capture} {
		ds, err := wasapi.Devices(f, wasapi.StateActive)
		if err != nil {
			return nil, err
		}
		for _, d := range ds {
			rows = append(rows, Endpoint{d.ID, d.Name, f == wasapi.Capture})
		}
	}
	return rows, nil
}

// Forward is scoped to one physical push-to-talk press. Do not drain on
// release. Drop captured data if cancelled while waiting on the input device.
func Forward(ctx context.Context, mic, output string) error {
	if mic == "" || output == "" || mic == output {
		return fmt.Errorf("Некорректная пара устройств")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	cfg := wasapi.Config{Rate: Rate, Channels: 1, Format: wasapi.S16}
	w, e := wasapi.OpenPlayback(output, cfg)
	if e != nil {
		return e
	}
	defer w.Close()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	c, e := wasapi.OpenCapture(mic, cfg)
	if e != nil {
		return e
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close(); w.Close() })
	defer stop()
	return forwardFrames(ctx, c, w)
}
