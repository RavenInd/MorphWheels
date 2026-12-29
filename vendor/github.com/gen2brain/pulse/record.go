package pulse

import (
	"context"
	"time"
)

// RecordOptions configures a record stream.
type RecordOptions struct {
	// Spec is the sample format; required.
	Spec SampleSpec
	// Map is the channel map; nil means DefaultChannelMap.
	Map ChannelMap
	// Source is the source name; empty means the default source, "@DEFAULT_MONITOR@" the default sink's monitor.
	Source string
	// Name is the stream's media.name.
	Name string
	// Properties are added to the stream's property list.
	Properties Proplist
	// Volume is the initial volume; nil lets the server choose.
	Volume CVolume
	// Mute starts the stream muted.
	Mute bool
	// Latency requests a fragment size and sets FlagAdjustLatency; zero keeps the server's default.
	Latency time.Duration
	// Buffer requests buffer attributes; only MaxLength and FragSize are used.
	Buffer *BufferAttr
	// Corked creates the stream paused.
	Corked bool
	// Flags are passed to the server.
	Flags StreamFlags
	// DirectOnInput records only this sink input.
	DirectOnInput *uint32
}

// Record is a stream of audio from a source.
type Record struct {
	base

	queue    [][]byte
	buffered int
}

// NewRecord creates a record stream.
func (c *Client) NewRecord(ctx context.Context, o RecordOptions) (*Record, error) {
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
		attr.FragSize = bytesFor(o.Latency, o.Spec)
		flags |= FlagAdjustLatency
	}

	attr = attr.request()

	source := o.Source
	if source == "" {
		source = c.conf.defaultSource
	}

	direct := uint32(InvalidIndex)
	if o.DirectOnInput != nil {
		direct = *o.DirectOnInput
	}

	r := &Record{}
	r.init(c, &recordCommands, r)

	props := streamProperties(o.Name, o.Properties)
	v := c.version

	err = c.createStream(ctx, cmdCreateRecordStream, cmdDeleteRecordStream, func(e *encoder) {
		encodeStreamCommon(e, o.Spec, cmap, source, attr.MaxLength, o.Corked)
		e.u32(attr.FragSize)
		encodeFlags(e, flags)
		e.boolean(flags&FlagPeakDetect != 0)
		e.boolean(flags&FlagAdjustLatency != 0)
		e.proplist(props)
		e.u32(direct)

		if v >= 14 {
			e.boolean(flags&FlagEarlyRequests != 0)
		}

		if v >= 15 {
			e.boolean(flags&FlagDontInhibitAutoSuspend != 0)
			e.boolean(flags&FlagFailOnSuspend != 0)
		}

		if v >= 22 {
			e.u8(0)
			e.cvolume(vol)
			e.boolean(o.Mute)
			e.boolean(o.Volume != nil)
			e.boolean(o.Mute)
			e.boolean(flags&FlagRelativeVolume != 0)
			e.boolean(flags&FlagPassthrough != 0)
		}
	}, r)
	if err != nil {
		return nil, err
	}

	return r, nil
}

func (r *Record) bind(b []byte) error {
	d := &decoder{b: b}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.channel = d.u32()
	r.index = d.u32()
	r.attr.MaxLength, r.attr.FragSize = d.u32(), d.u32()

	return r.created(d, 22)
}

func (r *Record) data(f frame) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.err != nil {
		return nil
	}

	if r.buffered+len(f.payload) > int(r.attr.MaxLength) {
		r.overflows++

		return nil
	}

	r.queue = append(r.queue, append([]byte(nil), f.payload...))
	r.buffered += len(f.payload)
	r.cond.Broadcast()

	return nil
}

func (r *Record) message(cmd uint32, d *decoder) error {
	var (
		on      bool
		idx     uint32
		name    string
		attr    BufferAttr
		latency time.Duration
	)

	switch cmd {
	case cmdRecordStreamSuspended:
		on = d.boolean()
	case cmdRecordStreamMoved:
		idx, name, on = d.u32(), d.optStr(), d.boolean()
		attr.MaxLength, attr.FragSize = d.u32(), d.u32()
		latency = usec(d)
	case cmdRecordBufferAttrChanged:
		attr.MaxLength, attr.FragSize = d.u32(), d.u32()
		latency = usec(d)
	case cmdRecordStreamEvent:
		_, _ = d.str(), d.proplist()
	}

	if err := d.finish(); err != nil {
		return err
	}

	if cmd == cmdRecordStreamKilled {
		r.killed()

		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	switch cmd {
	case cmdRecordStreamSuspended:
		r.suspended = on
	case cmdRecordStreamMoved:
		r.moved(idx, name, on, attr, latency)
	case cmdRecordBufferAttrChanged:
		r.attr, r.latency = attr, latency
	}

	return nil
}

// Read blocks until audio is available and returns what fits in b.
func (r *Record) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	for len(r.queue) == 0 && r.err == nil {
		r.cond.Wait()
	}

	if len(r.queue) == 0 || r.err == ErrStreamClosed {
		return 0, r.err
	}

	n := 0

	for n < len(b) && len(r.queue) > 0 {
		k := copy(b[n:], r.queue[0])
		n += k

		if k == len(r.queue[0]) {
			r.queue[0] = nil
			r.queue = r.queue[1:]
		} else {
			r.queue[0] = r.queue[0][k:]
		}
	}

	r.buffered -= n

	return n, nil
}

// Buffered is the number of bytes received and not yet read.
func (r *Record) Buffered() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.buffered
}

func (r *Record) discard() {
	r.mu.Lock()
	r.queue, r.buffered = nil, 0
	r.mu.Unlock()
}

// Cork pauses or resumes the stream.
func (r *Record) Cork(ctx context.Context, cork bool) error { return r.cork(ctx, cork) }

// Flush discards the audio queued on the server and in the stream.
func (r *Record) Flush(ctx context.Context) error {
	return r.ackHook(ctx, cmdFlushRecordStream, nil, func(cmd uint32, _ []byte) {
		if cmd == cmdReply {
			r.discard()
		}
	})
}

// SetSampleRate changes the rate of a stream created with FlagVariableRate.
func (r *Record) SetSampleRate(ctx context.Context, rate int) error {
	return r.setSampleRate(ctx, rate)
}

// SetBufferAttr requests new buffer attributes and returns those the server chose.
func (r *Record) SetBufferAttr(ctx context.Context, a BufferAttr, flags StreamFlags) (BufferAttr, error) {
	if err := r.alive(); err != nil {
		return BufferAttr{}, err
	}

	a = a.request()

	d, err := r.c.request(ctx, cmdSetRecordStreamBufferAttr, func(e *encoder) {
		e.u32(r.channel)
		e.u32(a.MaxLength)
		e.u32(a.FragSize)
		e.boolean(flags&FlagAdjustLatency != 0)

		if r.c.version >= 14 {
			e.boolean(flags&FlagEarlyRequests != 0)
		}
	})
	if err != nil {
		return BufferAttr{}, err
	}

	var got BufferAttr

	got.MaxLength, got.FragSize = d.u32(), d.u32()
	latency := usec(d)

	if err := d.finish(); err != nil {
		return BufferAttr{}, err
	}

	r.mu.Lock()
	r.attr, r.latency = got, latency
	r.mu.Unlock()

	return got, nil
}

// UpdateProperties changes the stream's property list.
func (r *Record) UpdateProperties(ctx context.Context, mode PropertyMode, props Proplist) error {
	return r.updateProperties(ctx, mode, props)
}

// RemoveProperties removes keys from the stream's property list.
func (r *Record) RemoveProperties(ctx context.Context, keys ...string) error {
	return r.removeProperties(ctx, keys)
}

// Timing queries the stream's position and latency, including the audio not yet read.
func (r *Record) Timing(ctx context.Context) (*Timing, error) {
	t, err := r.timing(ctx)
	if err != nil {
		return nil, err
	}

	t.Latency += durationOf(int64(r.Buffered()), r.SampleSpec())

	return t, nil
}

// Close deletes the stream; a blocked Read returns ErrStreamClosed.
func (r *Record) Close() error {
	err := r.close()
	r.discard()

	return err
}

// Index is the server's source output index of the stream.
func (r *Record) Index() uint32 { return r.index }

// SampleSpec is the sample format the server accepted.
func (r *Record) SampleSpec() SampleSpec { return r.sampleSpec() }

// ChannelMap is the channel map the server accepted.
func (r *Record) ChannelMap() ChannelMap { return r.cmap }

// BufferAttr returns the current buffer attributes.
func (r *Record) BufferAttr() BufferAttr { return r.bufferAttr() }

// ConfiguredLatency is the source latency the server configured for the stream.
func (r *Record) ConfiguredLatency() time.Duration { return r.configuredLatency() }

// Source returns the index and name of the source the stream records from.
func (r *Record) Source() (uint32, string) { return r.device() }

// Suspended reports whether the source is suspended.
func (r *Record) Suspended() bool { return r.isSuspended() }

// Overflows counts the chunks dropped while the buffer was full.
func (r *Record) Overflows() int { return r.overflowCount() }

// Err returns the error that ended the stream, nil while it is open.
func (r *Record) Err() error { return r.error() }
