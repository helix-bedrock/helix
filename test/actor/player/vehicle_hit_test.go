package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// floorY is the height of the stone floor of openFloor.
const floorY = -2

// openFloor opens a world with mobs, fire and TNT that explodes, and a stone floor in the chunk at 0,0.
func openFloor(t *testing.T) *playertest.World {
	t.Helper()
	w := playertest.Open(t, player.Start{Owned: true, Fire: true})
	w.HostIn.SetUpMobs()
	*w.In.Flush = func() {}
	w.HostIn.Rules().TNTExplodes = true
	w.Run(func(r *world.Region) { regiontest.StoneFloor(t, r, w.Blocks, floorY) })
	return w
}

// TestVehiclesBurn is what fire does to vehicles on BDS 1.26.70: a boat and a cart break
// within a few ticks, and the boat lights a candle beside the fire.
func TestVehiclesBurn(t *testing.T) {
	t.Parallel()
	w := openFloor(t)
	fire, candle := cube.Pos{4, floorY + 1, 8}, cube.Pos{5, floorY + 1, 8}
	w.Run(func(r *world.Region) {
		w.Set(t, r, fire.Side(cube.FaceDown), blockname.Netherrack, nil)
		w.Set(t, r, fire, blockname.Fire, map[string]any{statename.Age: int32(0)})
		w.Set(t, r, candle, blockname.Candle, map[string]any{statename.Lit: uint8(0), statename.Candles: int32(0)})
	})
	boat := w.Host.SpawnBoat(w.Dim, 0, false, mgl32.Vec3{4.9, floorY + 1, 8.5}, 0)
	cart := w.Host.SpawnMinecart(w.Dim, entityname.Minecart, mgl32.Vec3{4.3, floorY + 1 + vehicle.CartOffset, 8.5})
	w.Wait(t, func(*world.Region) bool { return boat.Entity().Removed() && playertest.Minecart(cart).Gone() })
	w.Run(func(r *world.Region) {
		if b, _ := r.Block(candle, 0); w.Blocks.States(b)[statename.Lit] != uint8(1) {
			t.Error("the burning boat did not light the candle")
		}
	})
}

// TestTNTCartLit is what lights a TNT cart on BDS 1.26.70, and what is heard of it: fire
// does with the fuse's sound, a rail without, a blast does not light it.
func TestTNTCartLit(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		light  func(m *player.Minecart)
		lit    bool
		sounds int
	}{
		"fire":  {(*player.Minecart).Burn, true, 1},
		"rail":  {func(m *player.Minecart) { playertest.Minecart(m).Light(player.CartTNTFuse) }, true, 0},
		"blast": {func(m *player.Minecart) { m.BlastHit(20, player.DamageSource{}) }, false, 0},
	} {
		w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
		log := &regiontest.PacketLog{}
		watcher := w.Dim.AddViewer(log.Add, func() {})
		t.Cleanup(watcher.Close)
		watcher.Move(mcdb.ChunkPos{}, 2)
		<-watcher.Ready()
		m := w.Host.SpawnMinecart(w.Dim, entityname.TntMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 10.5})
		w.Wait(t, func(*world.Region) bool { return m.Entity() != nil && m.Entity().Region() != nil })
		w.Run(func(*world.Region) {
			c.light(m)
			if playertest.Minecart(m).Lit() != c.lit || playertest.Minecart(m).Gone() || c.lit && *playertest.Minecart(m).Fuse != player.CartTNTFuse {
				t.Errorf("%s: lit %v fuse %d gone %v", name, playertest.Minecart(m).Lit(), *playertest.Minecart(m).Fuse, playertest.Minecart(m).Gone())
			}
		})
		// What a tick sends goes out at its end.
		w.WaitTicks(t, 2)
		sounds := 0
		for _, pk := range log.Packets() {
			if ev, ok := pk.(*packet.LevelEvent); ok && ev.EventType == packet.LevelEventSoundFuse {
				sounds++
			}
		}
		if sounds != c.sounds {
			t.Errorf("%s: %d fuse sounds, want %d", name, sounds, c.sounds)
		}
	}
}
