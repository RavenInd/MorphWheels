## pulse
[![Status](https://github.com/gen2brain/pulse/actions/workflows/test.yml/badge.svg)](https://github.com/gen2brain/pulse/actions)
[![Go Reference](https://pkg.go.dev/badge/github.com/gen2brain/pulse.svg)](https://pkg.go.dev/github.com/gen2brain/pulse)

`pulse` is a [PulseAudio](https://www.freedesktop.org/wiki/Software/PulseAudio/) client that speaks
the native protocol in pure Go. No CGo, no dependencies. It works with PulseAudio and with
PipeWire's `pipewire-pulse`.

### Usage

Connect to the server found the way libpulse finds it (`PULSE_SERVER`, `client.conf`, the
runtime directory):

```go
c, err := pulse.Connect(ctx, pulse.Options{Name: "myapp"})
defer c.Close()

info, err := c.ServerInfo(ctx)
sinks, err := c.Sinks(ctx)
```

Volumes, defaults, ports, profiles and modules:

```go
err = c.SetSinkVolume(ctx, "@DEFAULT_SINK@", pulse.CVolume{pulse.VolumeNorm / 2, pulse.VolumeNorm / 2})
err = c.SetDefaultSink(ctx, sinks[0].Name)
err = c.MoveSinkInput(ctx, index, sinks[0].Name)
idx, err := c.LoadModule(ctx, "module-null-sink", "sink_name=test")
```

Events, until the context ends:

```go
events, err := c.Subscribe(ctx, pulse.MaskSink|pulse.MaskSinkInput)
for e := range events {
	fmt.Println(e.Type, e.Facility, e.Index)
}
```

Playback, with `Write` blocking until the server asks for more:

```go
p, err := c.NewPlayback(ctx, pulse.PlaybackOptions{
	Spec:    pulse.SampleSpec{Format: pulse.FormatS16LE, Channels: 2, Rate: 48000},
	Latency: 50 * time.Millisecond,
})
defer p.Close()

_, err = p.Write(pcm)
err = p.Drain(ctx)
```

Record from a source or from what a sink plays:

```go
r, err := c.NewRecord(ctx, pulse.RecordOptions{
	Spec:   pulse.SampleSpec{Format: pulse.FormatF32LE, Channels: 2, Rate: 48000},
	Source: "@DEFAULT_MONITOR@",
})

_, err = r.Read(buf)
```

See [cmd/pulsectl](cmd/pulsectl) and the tests for complete examples.

### Notes

Audio travels inline over the socket; shared memory is never negotiated.

Every request takes a context. `pipewire-pulse` can take a long time to answer a stream creation,
so do not give it a short deadline.

`pipewire-pulse` applies some changes after acknowledging them: a request that changes the
default sink, a volume or a cork state can return before the next query shows the change.
