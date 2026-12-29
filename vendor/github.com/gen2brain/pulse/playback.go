package pulse

import (
	"context"
	"fmt"
	"sync"
	"time"
)

const chunkMax = 64 << 10

// PlaybackOptions configures a playback stream.
type PlaybackOptions struct {
	// Spec is the sample format; required.
	Spec SampleSpec
	// Map is the channel map; nil means DefaultChannelMap.
	Map ChannelMap
	// Sink is the sink name; empty means the default sink.
	Sink string
	// Name is the stream's media.name.
	Name string
	// Properties are added to the stream's property list.
	Properties Proplist
	// Volume is the initial volume; nil lets the server choose.
	Volume CVolume
	// Mute starts the stream muted.
	Mute bool
	// Latency requests a total latency and sets FlagAdjustLatency; zero keeps the server's default.
	Latency time.Duration
	// Buffer requests buffer attributes; FragSize is ignored.
	Buffer *BufferAttr
	// Corked creates the stream paused.
	Corked bool
	// Flags are passed to the server.
	Flags StreamFlags
}

// Playback is a stream of audio to a sink.
type Playback struct {
	base

	wmu        sync.Mutex
	requested  int
	carry      []byte
	started    bool
	underflows int
}

func checkStream(spec SampleSpec, cmap ChannelMap, vol CVolume) (ChannelMap, CVolume, error) {
	if !spec.Valid() {
		return nil, nil, fmt.Errorf("%w: sample spec %+v", ErrInvalid, spec)
	}

	if cmap == nil {
		cmap = DefaultChannelMap(spec.Channels)
	}

	if len(cmap) != spec.Channels || (vol != nil && len(vol) != spec.Channels) {
		return nil, nil, fmt.Errorf("%w: %d channels with a map of %d and a volume of %d", ErrInvalid, spec.Channels, len(cmap), len(vol))
	}

	if vol == nil {
		vol = make(CVolume, spec.Channels)
		for i := range vol {
			vol[i] = VolumeNorm
		}
	}

	return cmap, vol, nil
}

// NewPlayback creates a playback stream.
func (c *Client) NewPlayback(ctx context.Context, o PlaybackOptions) (*Playback, error) {
	cmap, vol, err := checkStream(o.Spec, o.Map, o.Volume)
	if err != nil {
		return nil, err
	}

	var attr BufferAttr
	if o.Buffer != nil {
		attr = *o.Buffer
	}

	flags := o.Flags
	if o.Latency > 0 {
		attr.TargetLength = bytesFor(o.Latency, o.Spec)
		flags |= FlagAdjustLatency
	}

	attr = attr.request()

	sink := o.Sink
	if sink == "" {
		sink = c.conf.defaultSink
	}

	p := &Playback{}
	p.init(c, &playbackCommands, p)

	props := streamProperties(o.Name, o.Properties)
	v := c.version

	err = c.createStream(ctx, cmdCreatePlaybackStream, cmdDeletePlaybackStream, func(e *encoder) {
		encodeStreamCommon(e, o.Spec, cmap, sink, attr.MaxLength, o.Corked)
		e.u32(attr.TargetLength)
		e.u32(attr.Prebuf)
		e.u32(attr.MinRequest)
		e.u32(c.nextSyncID())
		e.cvolume(vol)
		encodeFlags(e, flags)
		e.boolean(o.Mute)
		e.boolean(flags&FlagAdjustLatency != 0)
		e.proplist(props)

		if v >= 14 {
			e.boolean(o.Volume != nil)
			e.boolean(flags&FlagEarlyRequests != 0)
		}

		if v >= 15 {
			e.boolean(o.Mute)
			e.boolean(flags&FlagDontInhibitAutoSuspend != 0)
			e.boolean(flags&FlagFailOnSuspend != 0)
		}

		if v >= 17 {
			e.boolean(flags&FlagRelativeVolume != 0)
		}

		if v >= 18 {
			e.boolean(flags&FlagPassthrough != 0)
		}

		if v >= 21 {
			e.u8(0)
		}
	}, p)
	if err != nil {
		return nil, err
	}

	return p, nil
}

func (p *Playback) bind(b []byte) error {
	d := &decoder{b: b}

	p.mu.Lock()
	defer p.mu.Unlock()

	p.channel = d.u32()
	p.index = d.u32()
	p.requested += int(d.u32())
	p.attr.MaxLength, p.attr.TargetLength, p.attr.Prebuf, p.attr.MinRequest = d.u32(), d.u32(), d.u32(), d.u32()

	return p.created(d, 21)
}

func (p *Playback) data(frame) error {
	return fmt.Errorf("%w: data on playback channel", ErrProtocol)
}

func (p *Playback) message(cmd uint32, d *decoder) error {
	var (
		n       uint32
		on      bool
		idx     uint32
		name    string
		attr    BufferAttr
		latency time.Duration
	)

	switch cmd {
	case cmdRequest:
		n = d.u32()
	case cmdUnderflow:
		if p.c.version >= 23 {
			_ = d.s64()
		}
	case cmdPlaybackStreamSuspended:
		on = d.boolean()
	case cmdPlaybackStreamMoved:
		idx, name, on = d.u32(), d.optStr(), d.boolean()
		attr.MaxLength, attr.TargetLength, attr.Prebuf, attr.MinRequest = d.u32(), d.u32(), d.u32(), d.u32()
		latency = usec(d)
	case cmdPlaybackBufferAttrChanged:
		attr.MaxLength, attr.TargetLength, attr.Prebuf, attr.MinRequest = d.u32(), d.u32(), d.u32(), d.u32()
		latency = usec(d)
	case cmdPlaybackStreamEvent:
		_, _ = d.str(), d.proplist()
	}

	if err := d.finish(); err != nil {
		return err
	}

	if cmd == cmdPlaybackStreamKilled {
		p.killed()

		return nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	switch cmd {
	case cmdRequest:
		p.requested += int(n)
		p.cond.Broadcast()
	case cmdOverflow:
		p.overflows++
	case cmdUnderflow:
		p.underflows++
	case cmdStarted:
		p.started = true
	case cmdPlaybackStreamSuspended:
		p.suspended = on
	case cmdPlaybackStreamMoved:
		p.moved(idx, name, on, attr, latency)
	case cmdPlaybackBufferAttrChanged:
		p.attr, p.latency = attr, latency
	}

	return nil
}

func (p *Playback) reserve(want int) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for p.requested <= 0 && p.err == nil {
		p.cond.Wait()
	}

	if p.err != nil {
		return 0, p.err
	}

	n := p.requested / p.frame * p.frame
	n = min(max(n, p.frame), want, chunkMax/p.frame*p.frame)
	p.requested -= n

	return n, nil
}

func (p *Playback) send(b []byte) (int, error) {
	n, err := p.reserve(len(b))
	if err != nil {
		return 0, err
	}

	if err := p.c.writeData(p.channel, b[:n]); err != nil {
		return 0, err
	}

	return n, nil
}

func (p *Playback) fill(b []byte) (int, []byte, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(p.carry) == 0 && len(b) >= p.frame {
		return 0, nil, false
	}

	k := min(p.frame-len(p.carry), len(b))
	p.carry = append(p.carry, b[:k]...)

	if len(p.carry) < p.frame {
		return k, nil, true
	}

	f := append([]byte(nil), p.carry...)
	p.carry = p.carry[:0]

	return k, f, true
}

// Write queues audio, blocking until the server asks for it; partial frames are held until complete.
func (p *Playback) Write(b []byte) (int, error) {
	p.wmu.Lock()
	defer p.wmu.Unlock()

	total := 0

	for len(b) > 0 {
		if k, f, held := p.fill(b); held {
			if f != nil {
				if _, err := p.send(f); err != nil {
					return total, err
				}
			}

			b = b[k:]
			total += k

			continue
		}

		n, err := p.send(b[:len(b)/p.frame*p.frame])
		total += n
		b = b[n:]

		if err != nil {
			return total, err
		}
	}

	return total, nil
}

// Drain waits until everything written has been played.
func (p *Playback) Drain(ctx context.Context) error {
	return p.ack(ctx, cmdDrainPlaybackStream, nil)
}

// Cork pauses or resumes the stream.
func (p *Playback) Cork(ctx context.Context, cork bool) error { return p.cork(ctx, cork) }

// Flush discards the audio queued on the server and any held partial frame.
func (p *Playback) Flush(ctx context.Context) error {
	p.mu.Lock()
	p.carry = p.carry[:0]
	p.mu.Unlock()

	return p.ack(ctx, cmdFlushPlaybackStream, nil)
}

// Trigger starts playback before the prebuffer is full.
func (p *Playback) Trigger(ctx context.Context) error {
	return p.ack(ctx, cmdTriggerPlaybackStream, nil)
}

// Prebuf pauses playback until the prebuffer is full again.
func (p *Playback) Prebuf(ctx context.Context) error {
	return p.ack(ctx, cmdPrebufPlaybackStream, nil)
}

// SetSampleRate changes the rate of a stream created with FlagVariableRate.
func (p *Playback) SetSampleRate(ctx context.Context, rate int) error {
	return p.setSampleRate(ctx, rate)
}

// SetBufferAttr requests new buffer attributes and returns those the server chose.
func (p *Playback) SetBufferAttr(ctx context.Context, a BufferAttr, flags StreamFlags) (BufferAttr, error) {
	if err := p.alive(); err != nil {
		return BufferAttr{}, err
	}

	a = a.request()

	d, err := p.c.request(ctx, cmdSetPlaybackStreamBufferAttr, func(e *encoder) {
		e.u32(p.channel)
		e.u32(a.MaxLength)
		e.u32(a.TargetLength)
		e.u32(a.Prebuf)
		e.u32(a.MinRequest)
		e.boolean(flags&FlagAdjustLatency != 0)

		if p.c.version >= 14 {
			e.boolean(flags&FlagEarlyRequests != 0)
		}
	})
	if err != nil {
		return BufferAttr{}, err
	}

	var got BufferAttr

	got.MaxLength, got.TargetLength, got.Prebuf, got.MinRequest = d.u32(), d.u32(), d.u32(), d.u32()
	latency := usec(d)

	if err := d.finish(); err != nil {
		return BufferAttr{}, err
	}

	p.mu.Lock()
	p.attr, p.latency = got, latency
	p.mu.Unlock()

	return got, nil
}

// UpdateProperties changes the stream's property list.
func (p *Playback) UpdateProperties(ctx context.Context, mode PropertyMode, props Proplist) error {
	return p.updateProperties(ctx, mode, props)
}

// RemoveProperties removes keys from the stream's property list.
func (p *Playback) RemoveProperties(ctx context.Context, keys ...string) error {
	return p.removeProperties(ctx, keys)
}

// Timing queries the stream's position and latency.
func (p *Playback) Timing(ctx context.Context) (*Timing, error) { return p.timing(ctx) }

// Close deletes the stream; a blocked Write returns ErrStreamClosed.
func (p *Playback) Close() error { return p.close() }

// Index is the server's sink input index of the stream.
func (p *Playback) Index() uint32 { return p.index }

// SampleSpec is the sample format the server accepted.
func (p *Playback) SampleSpec() SampleSpec { return p.sampleSpec() }

// ChannelMap is the channel map the server accepted.
func (p *Playback) ChannelMap() ChannelMap { return p.cmap }

// BufferAttr returns the current buffer attributes.
func (p *Playback) BufferAttr() BufferAttr { return p.bufferAttr() }

// ConfiguredLatency is the sink latency the server configured for the stream.
func (p *Playback) ConfiguredLatency() time.Duration { return p.configuredLatency() }

// Sink returns the index and name of the sink the stream plays to.
func (p *Playback) Sink() (uint32, string) { return p.device() }

// Suspended reports whether the sink is suspended.
func (p *Playback) Suspended() bool { return p.isSuspended() }

// Started reports whether the server has started playing the stream.
func (p *Playback) Started() bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.started
}

// Underflows counts the times the server ran out of audio.
func (p *Playback) Underflows() int {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.underflows
}

// Overflows counts the times more audio was written than the buffer holds.
func (p *Playback) Overflows() int { return p.overflowCount() }

// Err returns the error that ended the stream, nil while it is open.
func (p *Playback) Err() error { return p.error() }
