package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol/packet"
)

// TestWitherBarComesBack checks that the wither's boss bar is shown, as BDS does, to who saw it
// spawn and to who joins later, until their client registers for it and no more after, and that
// its health follows as it fills.
func TestWitherBarComesBack(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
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
	var lat sim.Latencies
	first, err := sim.NewBot(ctx, w.Memory, "first", 1, &lat, packet.IDBossEvent)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Close() }()
	onPlayer(ctx, t, w, first, func(p *player.Player) {
		p.SetGameMode(player.GameModeCreative)
		if _, ok := p.Host().SpawnMob(p.Dimension(), entityname.Wither, p.Position().Add(mgl32.Vec3{0, 4, 10}), 0); !ok {
			t.Error("no wither")
		}
	})
	shown := func(b *sim.Bot) (n int) {
		for _, pk := range b.Received(packet.IDBossEvent) {
			if e, ok := pk.(*packet.BossEvent); ok && e.EventType != packet.BossEventHealthPercentage {
				if e.EventType != packet.BossEventShow || e.BossBarTitle != "entity.wither.name" {
					t.Errorf("boss event %+v", e)
				}
				n++
			}
		}
		return n
	}
	health := func(b *sim.Bot) (n int) {
		for _, pk := range b.Received(packet.IDBossEvent) {
			if e, ok := pk.(*packet.BossEvent); ok && e.EventType == packet.BossEventHealthPercentage {
				n++
			}
		}
		return n
	}
	// register answers the bar as a client that takes it does.
	register := func(b *sim.Bot) {
		boss := b.Received(packet.IDBossEvent)[0].(*packet.BossEvent).BossEntityUniqueID
		if err := b.Send(&packet.BossEvent{BossEntityUniqueID: boss, EventType: packet.BossEventRegisterPlayer}); err != nil {
			t.Fatal(err)
		}
	}
	// settled waits until b is offered the bar no more: one not registered gets it every second.
	settled := func(b *sim.Bot) {
		for range 10 {
			n := shown(b)
			if time.Sleep(3 * time.Second); shown(b) == n {
				return
			}
		}
		t.Errorf("the bar is still offered to who has it: %d times", shown(b))
	}
	eventually(t, "the bar shown", func() bool { return shown(first) >= 1 })
	register(first)
	eventually(t, "the health following", func() bool { return health(first) >= 3 })
	later, err := sim.NewBot(ctx, w.Memory, "later", 2, &lat, packet.IDBossEvent, packet.IDAddActor)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = later.Close() }()
	eventually(t, "the bar shown to who joined later", func() bool { return shown(later) >= 1 })
	register(later)
	settled(later)
	settled(first)
	for _, pk := range later.Received(packet.IDAddActor) {
		if a, ok := pk.(*packet.AddActor); ok && a.EntityType == entityname.Wither {
			t.Logf("AddActor attrs %+v meta %v", a.Attributes, a.EntityMetadata)
		}
	}
}
