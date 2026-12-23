package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// TestWitherTargetsSurvivalPlayer checks that a wither targets a survival player near it once
// its charge-up is over, and climbs above them, as BDS's does.
func TestWitherTargetsSurvivalPlayer(t *testing.T) {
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
	b, err := sim.NewBot(ctx, w.Memory, "prey", 1, &lat, packet.IDAddActor, packet.IDSetActorData, packet.IDMoveActorDelta)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	var feetY float32
	onPlayer(ctx, t, w, b, func(p *player.Player) {
		p.SetGameMode(player.GameModeSurvival)
		feetY = p.Position().Y()
		if _, ok := p.Host().SpawnMob(p.Dimension(), entityname.Wither, p.Position().Add(mgl32.Vec3{0, 0, 12}), 0); !ok {
			t.Error("no wither")
		}
	})
	var rid uint64
	eventually(t, "the wither shown", func() bool {
		for _, pk := range b.Received(packet.IDAddActor) {
			if a, ok := pk.(*packet.AddActor); ok && a.EntityType == entityname.Wither {
				rid = a.EntityRuntimeID
				return true
			}
		}
		return false
	})
	time.Sleep(20 * time.Second)
	targeted := false
	for _, pk := range b.Received(packet.IDSetActorData) {
		if d, ok := pk.(*packet.SetActorData); ok && d.EntityRuntimeID == rid {
			if v, ok := d.EntityMetadata[protocol.EntityDataKeyTargetA].(int64); ok && v == b.UniqueID {
				targeted = true
			}
		}
	}
	top := float32(-1e9)
	for _, pk := range b.Received(packet.IDMoveActorDelta) {
		if d, ok := pk.(*packet.MoveActorDelta); ok && d.EntityRuntimeID == rid {
			if y, ok := d.PositionY.Value(); ok {
				top = max(top, y)
			}
		}
	}
	t.Logf("targeted %v, highest wither y %.2f, player feet %.2f", targeted, top, feetY)
	if !targeted {
		t.Error("the wither never targeted the survival player")
	}
	if top < feetY+3 {
		t.Errorf("the wither did not climb above the player: highest %.2f, player %.2f", top, feetY)
	}
}
