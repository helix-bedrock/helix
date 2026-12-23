package sim_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/entityname"
)

// removePlugin hears entities leaving the world without dying.
type removePlugin struct {
	helix.Plugin
	// mu guards heard.
	mu sync.Mutex
	// heard maps each entity heard leaving to the reasons it was heard with, in order.
	heard map[*world.Entity][]player.RemoveReason
}

// Info names the plugin.
func (*removePlugin) Info() helix.Info {
	return helix.Info{Name: "Removals", Description: "Hears entities removed."}
}

// Setup listens to EntityRemoveEvent.
func (rp *removePlugin) Setup(s *helix.Setup) error {
	return player.OnEntityRemove(s.Player, func(e *player.EntityRemoveEvent) {
		if e.Region == nil || e.Entity == nil {
			return
		}
		rp.mu.Lock()
		rp.heard[e.Entity] = append(rp.heard[e.Entity], e.Reason)
		rp.mu.Unlock()
	}, player.Normal)
}

// reasons is what the plugin heard for e.
func (rp *removePlugin) reasons(e *world.Entity) []player.RemoveReason {
	rp.mu.Lock()
	defer rp.mu.Unlock()
	return append([]player.RemoveReason(nil), rp.heard[e]...)
}

// A mob removed by a plugin fires EntityRemoveEvent once as a command removal, one that
// falls into the void once as out of the world, and one killed fires none.
func TestEntityRemoveEvent(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	rp := &removePlugin{heard: map[*world.Entity][]player.RemoveReason{}}
	w, err := sim.Start(ctx, sim.Config{Plugins: []helix.AnyPlugin{rp}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	alpha, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDAddActor, packet.IDRemoveActor)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alpha.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, alpha, fn) }
	var stood mgl32.Vec3
	on(func(p *player.Player) { stood = p.Position() })
	alpha.MoveTo(stood)
	spawn := func(at mgl32.Vec3) (*player.Mob, *world.Entity) {
		t.Helper()
		var m *player.Mob
		on(func(p *player.Player) {
			var ok bool
			if m, ok = p.Host().SpawnMobEvent(p.Dimension(), entityname.Cow, at, 0, "minecraft:spawn_adult"); !ok {
				t.Error("no cow")
			}
		})
		if m == nil {
			t.FailNow()
		}
		var e *world.Entity
		eventually(t, "cow in the world", func() bool {
			on(func(*player.Player) {
				if m.Dimension() != nil {
					e = m.Entity()
				}
			})
			return e != nil
		})
		return m, e
	}
	gone := func(what string, m *player.Mob) {
		t.Helper()
		eventually(t, what+" gone", func() bool {
			out := false
			on(func(*player.Player) { out = m.Dimension() == nil })
			return out
		})
	}
	want := func(what string, e *world.Entity, w ...player.RemoveReason) {
		t.Helper()
		got := rp.reasons(e)
		if len(got) != len(w) {
			t.Fatalf("%s: heard %v, want %v", what, got, w)
		}
		for i := range got {
			if got[i] != w[i] {
				t.Errorf("%s: heard %v, want %v", what, got, w)
			}
		}
	}

	removed, re := spawn(stood.Add(mgl32.Vec3{2, 0, 0}))
	on(func(*player.Player) { removed.Remove(); removed.Remove() })
	gone("removed cow", removed)
	want("removed cow", re, player.RemoveCommand)

	killed, ke := spawn(stood.Add(mgl32.Vec3{-2, 0, 0}))
	on(func(*player.Player) { killed.Kill() })
	gone("killed cow", killed)
	want("killed cow", ke)

	fell, fe := spawn(stood.Add(mgl32.Vec3{0, 0, 2}))
	// Persistent, so that it is the void and not its distance from alpha that takes it.
	on(func(*player.Player) { fell.SetPersistent(); fell.Teleport(mgl32.Vec3{stood[0], -200, stood[2] + 2}) })
	gone("cow in the void", fell)
	want("cow in the void", fe, player.RemoveOutOfWorld)
}
