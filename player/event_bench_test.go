package player

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/server/plugin"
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
	owners := plugin.NewOwners(nil)
	for i := range plugins {
		owner := owners.Get(strconv.Itoa(i))
		for range each {
			l.add(owner, Normal, func(e *benchEvent) { e.To[0]++ })
		}
	}
	l.freeze(new([]refresher))
	return l
}

func fireBench(l *listeners[benchEvent]) bool {
	e := benchEvent{To: [3]float32{1, 2, 3}}
	l.fire(&e)
	return e.Cancelled() || e.To[0] < 2
}

// BenchmarkEventFire fires one event to many plugins' listeners: 0 allocs/op at any number.
func BenchmarkEventFire(b *testing.B) {
	for _, n := range []struct{ plugins, each int }{{1, 1}, {50, 1}, {50, 50}} {
		b.Run(fmt.Sprintf("plugins=%d/each=%d", n.plugins, n.each), func(b *testing.B) {
			l := benchListeners(n.plugins, n.each)
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					if fireBench(l) {
						b.Error("listener did not run")
					}
				}
			})
		})
	}
}

// Firing to 50 plugins with 50 listeners each must not allocate.
func TestEventFireAllocs(t *testing.T) {
	l := benchListeners(50, 50)
	if n := testing.AllocsPerRun(1000, func() { fireBench(l) }); n != 0 {
		t.Fatalf("%v allocations per event, want 0", n)
	}
}

// BenchmarkMoveEvent is one player's movement told to 50 plugins with 50 listeners each, built
// as fireMove builds it: 0 allocs/op.
func BenchmarkMoveEvent(b *testing.B) {
	owners := plugin.NewOwners(nil)
	var l listeners[MoveEvent]
	for i := range 2500 {
		l.add(owners.Get(strconv.Itoa(i%50)), Normal, func(e *MoveEvent) {
			if e.ChangesBlock() {
				e.Cancel()
			}
		})
	}
	l.freeze(new([]refresher))
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		p := &Player{}
		for pb.Next() {
			e := MoveEvent{Player: p, To: mgl32.Vec3{0.1, 0, 0}}
			l.fire(&e)
			if e.Cancelled() {
				b.Error("cancelled")
			}
		}
	})
}
