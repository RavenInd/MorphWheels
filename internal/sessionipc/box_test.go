package sessionipc

import (
	"testing"
	"unsafe"
)

func TestLayout(t *testing.T) {
	var b Box
	if unsafe.Sizeof(b) != 960084 || unsafe.Offsetof(b.Arm) != 960060 || unsafe.Offsetof(b.Observations) != 960068 ||
		unsafe.Offsetof(b.ObservedAt) != 960076 || unsafe.Offsetof(b.PCM) != 60 || unsafe.Offsetof(b.Started) != 40 || unsafe.Offsetof(b.CaptureStats) != 56 || Magic != 0x4d572005 || Ready != 2 {
		t.Fatal("incompatible with voice/session/box.hpp")
	}
}
func TestPublish(t *testing.T) {
	b := new(Box)
	b.Magic.Store(Magic)
	b.State.Store(Ready)
	for _, size := range []int{0, 1, 960001, 960002} {
		if b.Publish(make([]byte, size), false) != 0 || b.Seq.Load() != 0 {
			t.Fatal(size)
		}
	}
	b.Seq.Store(^uint32(0))
	b.Ack.Store(^uint32(0))
	b.Cancel.Store(1)
	b.Started.Store(1)
	if b.Publish([]byte{2, 1}, true) != 1 || b.Probe.Load() != 1 || b.Started.Load() != 0 || b.Cancel.Load() != 0 || b.PCM[0] != 2 {
		t.Fatal("wrap or stale state")
	}
	if b.Publish([]byte{3, 3}, false) != 0 || b.PCM[0] != 2 {
		t.Fatal("busy slot overwritten")
	}
	b.Ack.Store(1)
	if b.Publish(make([]byte, 960000), false) != 2 || b.Probe.Load() != 0 {
		t.Fatal("max clip")
	}
	b.Ack.Store(2)
	b.Stop.Store(1)
	if b.Publish([]byte{1, 2}, false) != 0 {
		t.Fatal("stopping")
	}
}
func TestReceipts(t *testing.T) {
	b := new(Box)
	b.Seq.Store(2)
	b.Started.Store(1)
	b.Blocks.Store(3)
	b.Ack.Store(1)
	if b.Poll(1).Complete() || b.Poll(2).CanMonitor() || b.Poll(0).Ack {
		t.Fatal("stale receipt")
	}
	b.Started.Store(2)
	if r := b.Poll(2); !r.CanMonitor() || r.Complete() || r.Blocks != 0 {
		t.Fatal(r)
	}
	b.Ack.Store(2)
	for _, v := range []struct {
		started, blocks, result uint32
		ok                      bool
	}{{1, 3, 0, false}, {2, 0, 0, false}, {2, 3, 1, false}, {2, 3, 0, true}} {
		b.Started.Store(v.started)
		b.Blocks.Store(v.blocks)
		b.Result.Store(v.result)
		if r := b.Poll(2); r.CanMonitor() != v.ok || r.Complete() != v.ok {
			t.Fatal(r)
		}
	}
}
