package player

import (
	"errors"
	"sync/atomic"

	"github.com/helix-bedrock/helix/server/registry"
)

// Event is a kind of event of its own, beside the built-in ones: one Helix's own plugins
// declare (chat.Chat), or any plugin, for other plugins to listen to. Declare each kind once,
// at package level; listen to it as to a built-in event, in any mode; fire it where it
// happens:
//
//	var Greet = player.NewEvent[GreetEvent]()
//
//	err := player.Listen(s.Player, Greet, func(e *GreetEvent) { ... }, player.Normal)
//
//	if Greet.Has(host) {
//		e := GreetEvent{Player: p}
//		Greet.Fire(host, &e)
//	}
//
// An event type embeds Cancellable to be cancelled and implements Located to be scoped.
// Listeners belong to one server: two servers in one program never hear each other's events.
type Event[E any] struct{ id int }

// eventCount is how many kinds of events were declared.
var eventCount atomic.Int64

// NewEvent declares a kind of event. Runs: anywhere, usually once, at package level.
func NewEvent[E any]() *Event[E] { return &Event[E]{id: int(eventCount.Add(1) - 1)} }

// ErrNoEvent is returned for listening to a nil Event.
var ErrNoEvent = errors.New("player: listen to a nil event")

// Listen listens to ev with fn at priority p, as the On functions do for the built-in events.
func Listen[E any](s *Setup, ev *Event[E], fn func(e *E), p Priority, opts ...ListenOption) error {
	if ev == nil {
		return ErrNoEvent
	}
	if s.h.frozen {
		return registry.ErrFrozen
	}
	gs := s.h.game
	l, ok := gs.custom[ev.id].(*listeners[E])
	if !ok {
		l = &listeners[E]{}
		if gs.custom == nil {
			gs.custom = map[int]eventList{}
		}
		gs.custom[ev.id] = l
	}
	return addListener(s, l, fn, p, opts...)
}

// Has reports whether anyone on h's server listens to ev, so an event nobody hears is never
// built. Runs: anywhere.
func (ev *Event[E]) Has(h *Host) bool {
	l := ev.on(h)
	return l != nil && l.Has()
}

// Fire runs ev's listeners on e: those of the default and scoped modes on the caller's
// goroutine, in order, where they may cancel and change e, then a copy goes to the Global
// ones. A panicking listener is reported to its plugin and skipped. Runs: where what the
// event is about may be read and changed, such as the region of its player or block.
func (ev *Event[E]) Fire(h *Host, e *E) {
	if l := ev.on(h); l != nil {
		l.fire(e)
	}
}

// on is ev's listeners on h's server, nil if none.
func (ev *Event[E]) on(h *Host) *listeners[E] {
	if ev == nil || h == nil || h.game == nil || ev.id >= len(h.game.custom) {
		return nil
	}
	l, _ := h.game.custom[ev.id].(*listeners[E])
	return l
}

// freezeCustom gives the world listeners of its own for the custom events, by their ids.
func (g *gameplay) freezeCustom(custom map[int]eventList) {
	top := -1
	for id := range custom {
		top = max(top, id)
	}
	g.custom = make([]any, top+1)
	for id, l := range custom {
		l = l.copied()
		g.freezeEvent(l)
		g.custom[id] = l
	}
}
