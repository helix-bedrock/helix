package sim

import (
	"context"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/player"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// TestWitherWalkAwayAndBack walks a player out of a wither's chunks after its charge-up and
// back: the wither, saved and loaded again as its chunks left and came back, must not start
// its charge-up again (BDS restores its saved spawning frames, 0 once it is over).
func TestWitherWalkAwayAndBack(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	w, err := Start(ctx, Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat latencies
	b, err := newBot(ctx, w.memory, "walker", 1, &lat, packet.IDAddActor, packet.IDSetActorData, packet.IDBossEvent)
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
	time.Sleep(13 * time.Second) // past the 200-tick charge-up
	onPlayer(ctx, t, w, b, func(p *player.Player) {
		p.Teleport(p.Dimension(), home.Add(mgl32.Vec3{3000, 0, 3000}), world.Rotation{})
	})
	time.Sleep(15 * time.Second)
	before := len(b.Received(packet.IDSetActorData))
	onPlayer(ctx, t, w, b, func(p *player.Player) { p.Teleport(p.Dimension(), home, world.Rotation{}) })
	eventually(t, "the wither shown again", func() bool { n, _, _ := withers(); return n >= 2 })
	n, rid, meta := withers()
	t.Logf("AddActor #%d: key48=%v key105=%v", n, meta[protocol.EntityDataKeyInvulnerableTicks], meta[protocol.EntityDataKeySpawningFrames])
	time.Sleep(5 * time.Second)
	for _, pk := range b.Received(packet.IDSetActorData)[before:] {
		if d, ok := pk.(*packet.SetActorData); ok && d.EntityRuntimeID == rid {
			if v, ok := d.EntityMetadata[protocol.EntityDataKeyInvulnerableTicks]; ok {
				t.Errorf("after coming back: invulnerable ticks %v (charge-up again)", v)
				break
			}
		}
	}
	if v, ok := meta[protocol.EntityDataKeyInvulnerableTicks].(int32); ok && v > 0 {
		t.Errorf("AddActor after coming back has invulnerable ticks %d", v)
	}
	if v, ok := meta[protocol.EntityDataKeySpawningFrames].(int32); ok && v > 0 {
		t.Errorf("AddActor after coming back has spawning frames %d", v)
	}
}
