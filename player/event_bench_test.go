package player

import (
	"fmt"
	"log/slog"
	"testing"
)

// benchEvent is the size of a typical hot event, fired the way the engine fires one.
type benchEvent struct {
	Cancellable
	Player *Player
	From   [3]float32
	To     [3]float32
}

func benchListeners(plugins, each int) *listeners[benchEvent] {
	l := &listeners[benchEvent]{}
	for range plugins {
		for range each {
			l.add("bench", Normal, func(e *benchEvent) { e.To[0]++ })
		}
	}
	l.freeze()
	return l
}

func fireBench(l *listeners[benchEvent], log *slog.Logger) bool {
	e := benchEvent{To: [3]float32{1, 2, 3}}
	l.fire(log, &e)
	return e.Cancelled() || e.To[0] < 2
}

// BenchmarkEventFire fires one event to many plugins' listeners: 0 allocs/op at any number.
func BenchmarkEventFire(b *testing.B) {
	for _, n := range []struct{ plugins, each int }{{1, 1}, {50, 1}, {50, 50}} {
		b.Run(fmt.Sprintf("plugins=%d/each=%d", n.plugins, n.each), func(b *testing.B) {
			l, log := benchListeners(n.plugins, n.each), slog.New(slog.DiscardHandler)
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					if fireBench(l, log) {
						b.Error("listener did not run")
					}
				}
			})
		})
	}
}

// Firing to 50 plugins with 50 listeners each must not allocate.
func TestEventFireAllocs(t *testing.T) {
	l, log := benchListeners(50, 50), slog.New(slog.DiscardHandler)
	if n := testing.AllocsPerRun(1000, func() { fireBench(l, log) }); n != 0 {
		t.Fatalf("%v allocations per event, want 0", n)
	}
}
