package pulse

import (
	"context"
	"strconv"
	"sync"
)

// Facility is the kind of object an event is about.
type Facility uint32

// Event facilities.
const (
	FacilitySink         Facility = 0
	FacilitySource       Facility = 1
	FacilitySinkInput    Facility = 2
	FacilitySourceOutput Facility = 3
	FacilityModule       Facility = 4
	FacilityClient       Facility = 5
	FacilitySampleCache  Facility = 6
	FacilityServer       Facility = 7
	FacilityCard         Facility = 9
)

var facilityNames = [...]string{"sink", "source", "sink-input", "source-output", "module", "client", "sample-cache", "server", "", "card"}

// String returns the facility name.
func (f Facility) String() string {
	if int(f) < len(facilityNames) && facilityNames[f] != "" {
		return facilityNames[f]
	}

	return "facility " + strconv.Itoa(int(f))
}

// EventType tells whether an object appeared, changed or was removed.
type EventType uint32

// Event types.
const (
	EventNew    EventType = 0x00
	EventChange EventType = 0x10
	EventRemove EventType = 0x20
)

// String returns the event type name.
func (t EventType) String() string {
	switch t {
	case EventNew:
		return "new"
	case EventChange:
		return "change"
	case EventRemove:
		return "remove"
	}

	return "type " + strconv.Itoa(int(t))
}

// Mask selects the facilities a subscription receives.
type Mask uint32

// Subscription masks.
const (
	MaskSink         Mask = 1 << FacilitySink
	MaskSource       Mask = 1 << FacilitySource
	MaskSinkInput    Mask = 1 << FacilitySinkInput
	MaskSourceOutput Mask = 1 << FacilitySourceOutput
	MaskModule       Mask = 1 << FacilityModule
	MaskClient       Mask = 1 << FacilityClient
	MaskSampleCache  Mask = 1 << FacilitySampleCache
	MaskServer       Mask = 1 << FacilityServer
	MaskCard         Mask = 1 << FacilityCard
	MaskAll               = MaskSink | MaskSource | MaskSinkInput | MaskSourceOutput | MaskModule | MaskClient | MaskSampleCache | MaskServer | MaskCard
)

const (
	facilityMask  = 0x0F
	eventTypeMask = 0x30
)

// Event is a change notification from the server.
type Event struct {
	Facility Facility
	Type     EventType
	Index    uint32
}

type subscription struct {
	mask  Mask
	mu    sync.Mutex
	queue []Event
	wake  chan struct{}
}

func (s *subscription) push(e Event) {
	s.mu.Lock()
	s.queue = append(s.queue, e)
	s.mu.Unlock()

	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *subscription) pop() (Event, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.queue) == 0 {
		return Event{}, false
	}

	e := s.queue[0]
	s.queue[0] = Event{}
	s.queue = s.queue[1:]

	return e, true
}

func (c *Client) subscribeEvent(d *decoder) error {
	ev, index := d.u32(), d.u32()
	if err := d.finish(); err != nil {
		return err
	}

	e := Event{Facility: Facility(ev & facilityMask), Type: EventType(ev & eventTypeMask), Index: index}

	c.mu.Lock()
	defer c.mu.Unlock()

	for s := range c.subs {
		if s.mask&(1<<e.Facility) != 0 {
			s.push(e)
		}
	}

	return nil
}

func (c *Client) updateMask(ctx context.Context) error {
	c.subMu.Lock()
	defer c.subMu.Unlock()

	var m Mask

	c.mu.Lock()
	for s := range c.subs {
		m |= s.mask
	}
	c.mu.Unlock()

	if m == c.mask {
		return nil
	}

	if err := c.ack(ctx, cmdSubscribe, func(e *encoder) { e.u32(uint32(m)) }); err != nil {
		return err
	}

	c.mask = m

	return nil
}

// Subscribe delivers the server's events for mask until ctx ends or the connection closes.
func (c *Client) Subscribe(ctx context.Context, mask Mask) (<-chan Event, error) {
	if mask == 0 || mask&^MaskAll != 0 {
		return nil, ErrInvalid
	}

	s := &subscription{mask: mask, wake: make(chan struct{}, 1)}

	c.mu.Lock()
	c.subs[s] = struct{}{}
	c.mu.Unlock()

	if err := c.updateMask(ctx); err != nil {
		c.unsubscribe(s)

		return nil, err
	}

	ch := make(chan Event)

	go c.deliver(ctx, s, ch)

	return ch, nil
}

func (c *Client) unsubscribe(s *subscription) {
	c.mu.Lock()
	delete(c.subs, s)
	c.mu.Unlock()
}

func (c *Client) deliver(ctx context.Context, s *subscription, ch chan<- Event) {
	defer close(ch)
	defer func() {
		c.unsubscribe(s)

		select {
		case <-c.done:
		default:
			_ = c.updateMask(context.WithoutCancel(ctx))
		}
	}()

	for {
		e, ok := s.pop()
		if !ok {
			select {
			case <-s.wake:
				continue
			case <-ctx.Done():
				return
			case <-c.done:
				return
			}
		}

		select {
		case ch <- e:
		case <-ctx.Done():
			return
		case <-c.done:
			return
		}
	}
}
