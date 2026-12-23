package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestVehiclesBurn is what fire does to vehicles on BDS 1.26.70: a boat and a cart break
// within a few ticks, and the boat lights a candle beside the fire.
func TestVehiclesBurn(t *testing.T) {
	t.Parallel()
	p, d := chargeScene(t, func(*Setup) {})
	fire, candle := cube.Pos{4, chargeFloor + 1, 8}, cube.Pos{5, chargeFloor + 1, 8}
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, fire.Side(cube.FaceDown), blockname.Netherrack, nil)
		setNamed(t, p, r, fire, blockname.Fire, map[string]any{statename.Age: int32(0)})
		setNamed(t, p, r, candle, blockname.Candle, map[string]any{statename.Lit: uint8(0), statename.Candles: int32(0)})
	})
	boat := p.s.SpawnBoat(d, 0, false, mgl32.Vec3{4.9, chargeFloor + 1, 8.5}, 0)
	cart := p.s.SpawnMinecart(d, nameMinecart, mgl32.Vec3{4.3, chargeFloor + 1 + vehicle.CartOffset, 8.5})
	waitRegion(t, d, func(*world.Region) bool { return boat.gone && cart.gone })
	onRegion(d, func(r *world.Region) {
		if b, _ := r.Block(candle, 0); !p.s.fire.CandleLit(b) {
			t.Error("the burning boat did not light the candle")
		}
	})
}

// TestTNTCartLit is what lights a TNT cart on BDS 1.26.70, and what is heard of it: fire
// does with the fuse's sound, a rail without, a blast does not light it.
func TestTNTCartLit(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		light  func(m *Minecart)
		lit    bool
		sounds int
	}{
		"fire":  {(*Minecart).Burn, true, 1},
		"rail":  {func(m *Minecart) { m.light(cartTNTFuse) }, true, 0},
		"blast": {func(m *Minecart) { m.BlastHit(20, DamageSource{}) }, false, 0},
	} {
		p, d, y := cartWorld(t, blockname.Rail, railStates(0))
		log := &packetLog{}
		watcher := d.AddViewer(log.add, func() {})
		t.Cleanup(watcher.Close)
		watcher.Move(mcdb.ChunkPos{}, 2)
		<-watcher.Ready()
		m := p.s.SpawnMinecart(d, nameTNTMinecart, mgl32.Vec3{10.5, float32(y) + 0.5, 10.5})
		waitRegion(t, d, func(*world.Region) bool { return m.entity != nil && m.entity.Region() != nil })
		onRegion(d, func(*world.Region) {
			c.light(m)
			if m.lit != c.lit || m.gone || c.lit && m.fuse != cartTNTFuse {
				t.Errorf("%s: lit %v fuse %d gone %v", name, m.lit, m.fuse, m.gone)
			}
		})
		// What a tick sends goes out at its end.
		waitTicks(t, d, 2)
		sounds := 0
		log.mu.Lock()
		for _, pk := range log.pks {
			if ev, ok := pk.(*packet.LevelEvent); ok && ev.EventType == packet.LevelEventSoundFuse {
				sounds++
			}
		}
		log.mu.Unlock()
		if sounds != c.sounds {
			t.Errorf("%s: %d fuse sounds, want %d", name, sounds, c.sounds)
		}
	}
}
