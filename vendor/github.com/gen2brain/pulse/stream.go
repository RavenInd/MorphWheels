package pulse

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// StreamFlags adjust how the server handles a stream.
type StreamFlags uint32

// Stream flags.
const (
	FlagNoRemap StreamFlags = 1 << iota
	FlagNoRemix
	FlagFixFormat
	FlagFixRate
	FlagFixChannels
	FlagNoMove
	FlagVariableRate
	FlagAdjustLatency
	FlagEarlyRequests
	FlagDontInhibitAutoSuspend
	FlagFailOnSuspend
	FlagRelativeVolume
	FlagPassthrough
	FlagPeakDetect
)

// BufferDefault lets the server choose a buffer attribute.
const BufferDefault = ^uint32(0)

// BufferAttr are a stream's buffer sizes in bytes; zero fields are left to the server.
type BufferAttr struct {
	MaxLength    uint32
	TargetLength uint32
	Prebuf       uint32
	MinRequest   uint32
	FragSize     uint32
}

func orDefault(v uint32) uint32 {
	if v == 0 {
		return BufferDefault
	}

	return v
}

func (a BufferAttr) request() BufferAttr {
	return BufferAttr{orDefault(a.MaxLength), orDefault(a.TargetLength), orDefault(a.Prebuf), orDefault(a.MinRequest), orDefault(a.FragSize)}
}

// PropertyMode selects how properties are updated.
type PropertyMode uint32

// Property update modes.
const (
	PropertiesSet     PropertyMode = 0
	PropertiesMerge   PropertyMode = 1
	PropertiesReplace PropertyMode = 2
)

// ErrStreamClosed is returned by operations on a closed stream.
var ErrStreamClosed = errors.New("pulse: stream closed")

type streamKey struct {
	record  bool
	channel uint32
}

type stream interface {
	record() bool
	bind(payload []byte) error
	message(cmd uint32, d *decoder) error
	data(f frame) error
	fail(err error)
}

var streamMessages = map[uint32]bool{
	cmdRequest:                   false,
	cmdOverflow:                  false,
	cmdUnderflow:                 false,
	cmdStarted:                   false,
	cmdPlaybackStreamKilled:      false,
	cmdPlaybackStreamSuspended:   false,
	cmdPlaybackStreamMoved:       false,
	cmdPlaybackBufferAttrChanged: false,
	cmdPlaybackStreamEvent:       false,
	cmdRecordStreamKilled:        true,
	cmdRecordStreamSuspended:     true,
	cmdRecordStreamMoved:         true,
	cmdRecordBufferAttrChanged:   true,
	cmdRecordStreamEvent:         true,
}

func (c *Client) streamHandlers() {
	for cmd, record := range streamMessages {
		c.handlers[cmd] = func(d *decoder) error {
			ch := d.u32()
			if d.err != nil {
				return d.err
			}

			c.mu.Lock()
			s := c.streams[streamKey{record, ch}]
			c.mu.Unlock()

			if s == nil {
				return nil
			}

			return s.message(cmd, d)
		}
	}
}

func (c *Client) removeStream(s stream, channel uint32) {
	k := streamKey{s.record(), channel}

	c.mu.Lock()
	if c.streams[k] == s {
		delete(c.streams, k)
	}
	c.mu.Unlock()
}

func (c *Client) addStream(s stream, channel uint32) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.streams == nil {
		return c.err
	}

	c.streams[streamKey{s.record(), channel}] = s

	return nil
}

func (c *Client) createStream(ctx context.Context, cmd, deleteCmd uint32, body func(*encoder), s stream) error {
	var bindErr error

	hook := func(cmd uint32, payload []byte) {
		if cmd != cmdReply {
			return
		}

		if bindErr = s.bind(payload); bindErr != nil {
			return
		}

		if bindErr = c.addStream(s, (&decoder{b: payload}).u32()); bindErr != nil {
			s.fail(bindErr)
		}
	}

	_, ch, err := c.send(ctx, cmd, body, nil, hook)
	if err != nil {
		return err
	}

	select {
	case r := <-ch:
		if _, err := reply(r); err != nil {
			return err
		}

		if errors.Is(bindErr, ErrProtocol) {
			c.fail(bindErr)
		}

		return bindErr
	case <-c.done:
		return c.err
	case <-ctx.Done():
	}

	go func() {
		select {
		case r := <-ch:
			if r.cmd != cmdReply || bindErr != nil {
				return
			}

			channel := (&decoder{b: r.payload}).u32()
			s.fail(ErrStreamClosed)
			c.removeStream(s, channel)
			_ = c.ack(context.Background(), deleteCmd, func(e *encoder) { e.u32(channel) })
		case <-c.done:
		}
	}()

	return ctx.Err()
}

func (c *Client) nextSyncID() uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.syncID++

	return c.syncID
}

func bytesFor(d time.Duration, spec SampleSpec) uint32 {
	frames := int64(d) * int64(spec.Rate) / int64(time.Second)

	return uint32(min(frames*int64(spec.FrameSize()), int64(BufferDefault-1)))
}

func durationOf(n int64, spec SampleSpec) time.Duration {
	if spec.FrameSize() == 0 || spec.Rate == 0 {
		return 0
	}

	return time.Duration(n / int64(spec.FrameSize()) * int64(time.Second) / int64(spec.Rate))
}

func encodeStreamCommon(e *encoder, spec SampleSpec, cmap ChannelMap, device string, maxLength uint32, corked bool) {
	e.sampleSpec(spec)
	e.channelMap(cmap)
	e.u32(InvalidIndex)
	e.optStr(device)
	e.u32(maxLength)
	e.boolean(corked)
}

func encodeFlags(e *encoder, f StreamFlags) {
	for _, b := range []StreamFlags{FlagNoRemap, FlagNoRemix, FlagFixFormat, FlagFixRate, FlagFixChannels, FlagNoMove, FlagVariableRate} {
		e.boolean(f&b != 0)
	}
}

func streamProperties(name string, p Proplist) Proplist {
	props := Proplist{}

	for k, v := range p {
		props[k] = v
	}

	if name != "" {
		props["media.name"] = name
	} else if props["media.name"] == "" {
		props["media.name"] = "pulse"
	}

	return props
}

// Timing is a snapshot of a stream's position and latency.
type Timing struct {
	DeviceLatency time.Duration
	Transport     time.Duration
	Playing       bool
	WriteIndex    int64
	ReadIndex     int64
	Latency       time.Duration
}

func (c *Client) timing(ctx context.Context, cmd, channel uint32, spec SampleSpec, record bool) (*Timing, error) {
	d, err := c.request(ctx, cmd, func(e *encoder) {
		e.u32(channel)
		e.timeval(time.Now())
	})
	if err != nil {
		return nil, err
	}

	var t Timing

	sinkOrMonitor, source := usec(d), usec(d)
	t.Playing = d.boolean()
	local := d.timeval()
	_ = d.timeval()
	t.WriteIndex = d.s64()
	t.ReadIndex = d.s64()

	if !record {
		_, _ = d.u64(), d.u64()
	}

	if err := d.finish(); err != nil {
		return nil, err
	}

	t.DeviceLatency = sinkOrMonitor
	if rt := time.Since(local); rt > 0 {
		t.Transport = rt / 2
	}

	buffered := durationOf(t.WriteIndex-t.ReadIndex, spec)

	if record {
		t.DeviceLatency += source
		t.Latency = max(t.DeviceLatency+t.Transport+buffered, 0)
	} else {
		t.Latency = buffered + t.DeviceLatency
		if t.Playing {
			t.Latency -= t.Transport
		}

		t.Latency = max(t.Latency, 0)
	}

	return &t, nil
}

type streamCommands struct {
	record                                      bool
	delete, cork, rate, update, remove, latency uint32
}

var (
	playbackCommands = streamCommands{false, cmdDeletePlaybackStream, cmdCorkPlaybackStream,
		cmdUpdatePlaybackSampleRate, cmdUpdatePlaybackProplist, cmdRemovePlaybackProplist, cmdGetPlaybackLatency}
	recordCommands = streamCommands{true, cmdDeleteRecordStream, cmdCorkRecordStream,
		cmdUpdateRecordSampleRate, cmdUpdateRecordProplist, cmdRemoveRecordProplist, cmdGetRecordLatency}
)

type base struct {
	c       *Client
	cmds    *streamCommands
	owner   stream
	channel uint32
	index   uint32
	cmap    ChannelMap

	mu        sync.Mutex
	cond      sync.Cond
	spec      SampleSpec
	frame     int
	attr      BufferAttr
	latency   time.Duration
	devIndex  uint32
	devName   string
	suspended bool
	overflows int
	err       error
}

func (b *base) record() bool { return b.cmds.record }

func (b *base) fail(err error) {
	b.mu.Lock()
	if b.err == nil {
		b.err = err
	}
	b.cond.Broadcast()
	b.mu.Unlock()
}

func (b *base) alive() error {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.err
}

func (b *base) ack(ctx context.Context, cmd uint32, body func(*encoder)) error {
	return b.ackHook(ctx, cmd, body, nil)
}

func (b *base) ackHook(ctx context.Context, cmd uint32, body func(*encoder), hook func(uint32, []byte)) error {
	if err := b.alive(); err != nil {
		return err
	}

	d, err := b.c.roundTrip(ctx, cmd, func(e *encoder) {
		e.u32(b.channel)

		if body != nil {
			body(e)
		}
	}, nil, hook)
	if err != nil {
		return err
	}

	return d.finish()
}

func (b *base) init(c *Client, cmds *streamCommands, owner stream) {
	b.c, b.cmds, b.owner = c, cmds, owner
	b.cond.L = &b.mu
}

func (b *base) created(d *decoder, formatVersion int) error {
	b.spec = d.sampleSpec()
	b.cmap = d.channelMap()
	b.devIndex = d.u32()
	b.devName = d.optStr()
	b.suspended = d.boolean()
	b.latency = usec(d)

	if b.c.version >= formatVersion {
		_ = d.formatInfo()
	}

	b.frame = b.spec.FrameSize()

	if err := d.finish(); err != nil {
		return err
	}

	if !b.spec.Valid() || len(b.cmap) != b.spec.Channels {
		return fmt.Errorf("%w: stream spec %+v map %v", ErrProtocol, b.spec, b.cmap)
	}

	return nil
}

func (b *base) moved(index uint32, name string, suspended bool, attr BufferAttr, latency time.Duration) {
	b.devIndex, b.devName, b.suspended = index, name, suspended
	b.attr, b.latency = attr, latency
}

func (b *base) killed() {
	b.mu.Lock()
	if b.err == nil {
		b.err = ErrKilled
	}
	b.cond.Broadcast()
	b.mu.Unlock()

	b.c.removeStream(b.owner, b.channel)
}

func (b *base) close() error {
	b.mu.Lock()
	err := b.err
	if err == nil {
		b.err = ErrStreamClosed
	}
	b.cond.Broadcast()
	b.mu.Unlock()

	if err != nil {
		b.c.removeStream(b.owner, b.channel)

		return nil
	}

	err = b.c.ack(context.Background(), b.cmds.delete, func(e *encoder) { e.u32(b.channel) })
	b.c.removeStream(b.owner, b.channel)

	return err
}

func (b *base) cork(ctx context.Context, cork bool) error {
	return b.ack(ctx, b.cmds.cork, func(e *encoder) { e.boolean(cork) })
}

func (b *base) setSampleRate(ctx context.Context, rate int) error {
	if rate < 1 || rate > RateMax {
		return ErrInvalid
	}

	if err := b.ack(ctx, b.cmds.rate, func(e *encoder) { e.u32(uint32(rate)) }); err != nil {
		return err
	}

	b.mu.Lock()
	b.spec.Rate = rate
	b.mu.Unlock()

	return nil
}

func (b *base) updateProperties(ctx context.Context, mode PropertyMode, props Proplist) error {
	return b.ack(ctx, b.cmds.update, func(e *encoder) {
		e.u32(uint32(mode))
		e.proplist(props)
	})
}

func (b *base) removeProperties(ctx context.Context, keys []string) error {
	return b.ack(ctx, b.cmds.remove, func(e *encoder) {
		for _, k := range keys {
			e.str(k)
		}

		e.null()
	})
}

func (b *base) timing(ctx context.Context) (*Timing, error) {
	if err := b.alive(); err != nil {
		return nil, err
	}

	return b.c.timing(ctx, b.cmds.latency, b.channel, b.sampleSpec(), b.cmds.record)
}

func (b *base) sampleSpec() SampleSpec {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.spec
}

func (b *base) bufferAttr() BufferAttr {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.attr
}

func (b *base) configuredLatency() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.latency
}

func (b *base) device() (uint32, string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.devIndex, b.devName
}

func (b *base) isSuspended() bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.suspended
}

func (b *base) overflowCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.overflows
}

func (b *base) error() error {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.err
}
