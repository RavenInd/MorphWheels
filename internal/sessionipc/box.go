// Package sessionipc defines the wire format shared with MorphSession.
// The caller owns the mapping lifetime and serializes publishers.
package sessionipc

import "sync/atomic"

// Mirror of voice/session/box.hpp. Only the helper sees the APO mapping.
const Magic = 0x4d572005
const (
	Starting uint32 = iota + 1
	Ready
	Closing
	Closed
	Failed
)

type Box struct {
	Magic, State, Stop, Pulse, Seq, Ack, Cancel, Size, Result, Blocks, Started, Probe atomic.Uint32
	Discord, DiscordPhase, CaptureStats                                               atomic.Uint32
	PCM                                                                               [960000]byte
	Arm, Armed                                                                        atomic.Uint32
	Observations, ObservedAt                                                          [2]atomic.Uint32
}

// ReadyToWrite checks only the wire slot, not focus or audio routing.
func (b *Box) ReadyToWrite() bool {
	return b != nil && b.Magic.Load() == Magic && b.State.Load() == Ready && b.Stop.Load() == 0
}

func ValidSize(n int) bool { return n > 0 && n <= len(Box{}.PCM) && n%2 == 0 }

// Publish submits one PCM16 clip to an idle slot. Zero is never a valid
// sequence. The sequence store must be last so the peer sees the full clip.
func (b *Box) Publish(pcm []byte, probe bool) uint32 {
	if !ValidSize(len(pcm)) || !b.ReadyToWrite() || b.Seq.Load() != b.Ack.Load() {
		return 0
	}
	seq := b.Seq.Load() + 1
	if seq == 0 {
		seq = 1
	}
	if probe {
		b.Probe.Store(seq)
	} else {
		b.Probe.Store(0)
	}
	b.Cancel.Store(0)
	b.Started.Store(0)
	copy(b.PCM[:], pcm)
	b.Size.Store(uint32(len(pcm)))
	b.Seq.Store(seq)
	return seq
}

type Receipt struct {
	Seq, Blocks, Code uint32
	Started, Ack      bool
}

// Poll acquires the acknowledgement before reading the result words.
// A previous command's counters never count as evidence of playback.
func (b *Box) Poll(seq uint32) Receipt {
	r := Receipt{Seq: seq}
	if seq == 0 || b.Seq.Load() != seq {
		return r
	}
	r.Ack = b.Ack.Load() == seq
	r.Started = b.Started.Load() == seq
	if r.Ack {
		r.Blocks = b.Blocks.Load()
		r.Code = b.Result.Load()
	}
	return r
}

func (r Receipt) Complete() bool   { return r.Ack && r.Started && r.Blocks > 0 && r.Code == 0 }
func (r Receipt) CanMonitor() bool { return r.Started && (!r.Ack || r.Complete()) }
