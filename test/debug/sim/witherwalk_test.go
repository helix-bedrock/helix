package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// TestWitherWalkAwayAndBack walks a player out of a wither's chunks after its charge-up and
// back, from several distances: the client must be told again that its charge-up is over (the
// AddActor and, as BDS, the whole actor data after it), or it plays the charge-up again.
func TestWitherWalkAwayAndBack(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	w.Dim.Scheduler().SetTickLength(crashPlayerTick)
	var lat sim.Latencies
	b, err := sim.NewBot(ctx, w.Memory, "walker", 1, &lat, packet.IDAddActor, packet.IDSetActorData, packet.IDBossEvent)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	var home mgl32.Vec3
	onPlayer(ctx, t, w, b, func(p *player.Player) {
		p.SetGameMode(player.GameModeCreative)
		home = p.Position()
		if _, ok := p.Host().SpawnMob(p.Dimension(), entityname.Wither, home.Add(mgl32.Vec3{0, 4, 10}), 0); !ok {
			t.Error("no wither")
		}
	})
	withers := func() (n int, rid uint64, meta protocol.EntityMetadata) {
		for _, pk := range b.Received(packet.IDAddActor) {
			if a, ok := pk.(*packet.AddActor); ok && a.EntityType == entityname.Wither {
				n, rid, meta = n+1, a.EntityRuntimeID, a.EntityMetadata
			}
		}
		return n, rid, meta
	}
	eventually(t, "the wither shown", func() bool { n, _, _ := withers(); return n == 1 })
	_, first, _ := withers()
	eventually(t, "the charge-up to end", func() bool {
		left := int32(-1)
		for _, pk := range b.Received(packet.IDSetActorData) {
			if d, ok := pk.(*packet.SetActorData); ok && d.EntityRuntimeID == first {
				if v, ok := d.EntityMetadata[protocol.EntityDataKeyInvulnerableTicks].(int32); ok {
					left = v
				}
			}
		}
		return left == 0
	})
	for i, away := range []float32{100, 200, 400, 3000} {
		before := len(b.Received(packet.IDSetActorData))
		onPlayer(ctx, t, w, b, func(p *player.Player) {
			p.Teleport(p.Dimension(), home.Add(mgl32.Vec3{away, 0, 0}), world.Rotation{})
		})
		passTicks(t, w, int64(8*time.Second/world.TickDuration))
		onPlayer(ctx, t, w, b, func(p *player.Player) { p.Teleport(p.Dimension(), home, world.Rotation{}) })
		eventually(t, "the wither shown again", func() bool { n, _, _ := withers(); return n >= i+2 })
		n, rid, meta := withers()
		t.Logf("%v blocks away, AddActor #%d: key48=%v key105=%v", away, n, meta[protocol.EntityDataKeyInvulnerableTicks], meta[protocol.EntityDataKeySpawningFrames])
		passTicks(t, w, int64(3*time.Second/world.TickDuration))
		full := false
		for _, pk := range b.Received(packet.IDSetActorData)[before:] {
			d, ok := pk.(*packet.SetActorData)
			if !ok || d.EntityRuntimeID != rid {
				continue
			}
			if v, ok := d.EntityMetadata[protocol.EntityDataKeyInvulnerableTicks].(int32); ok && v > 0 {
				t.Errorf("%v blocks away, after coming back: invulnerable ticks %v (charge-up again)", away, v)
			}
			// The whole actor data again after the AddActor, as BDS: it carries spawning frames.
			if v, ok := d.EntityMetadata[protocol.EntityDataKeySpawningFrames].(int32); ok && v == 0 {
				full = true
			}
		}
		if !full {
			t.Errorf("%v blocks away: no whole actor data after the AddActor", away)
		}
		if v, ok := meta[protocol.EntityDataKeyInvulnerableTicks].(int32); !ok || v > 0 {
			t.Errorf("%v blocks away: AddActor invulnerable ticks %v, want 0", away, meta[protocol.EntityDataKeyInvulnerableTicks])
		}
		if v, ok := meta[protocol.EntityDataKeySpawningFrames].(int32); !ok || v > 0 {
			t.Errorf("%v blocks away: AddActor spawning frames %v, want 0", away, meta[protocol.EntityDataKeySpawningFrames])
		}
	}
}
