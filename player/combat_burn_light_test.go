package player

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
)

// TestBurningZombieLightsCandles stands a zombie on an unlit candle, candle cake and campfire:
// each lights once the zombie burns, as measured on BDS 1.26.70, and not before.
func TestBurningZombieLightsCandles(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"minecraft:zombie", armorStandID} {
		burningLights(t, id)
	}
}

// burningLights checks that a burning mob of type id lights a candle, a candle cake and a
// campfire, and a cold one none of them.
func burningLights(t *testing.T, id string) {
	t.Helper()
	p, d := chargeScene(t, func(*Setup) {})
	for x, c := range []struct {
		block  string
		states map[string]any
	}{
		{blockname.Candle, map[string]any{statename.Lit: uint8(0), statename.Candles: int32(0)}},
		{blockname.CandleCake, map[string]any{statename.Lit: uint8(0)}},
		{blockname.Campfire, map[string]any{statename.Extinguished: uint8(1)}},
	} {
		o := spawnSettled(t, p, d, id)
		onRegion(d, func(r *world.Region) {
			at := cube.Pos{2 + 4*x, chargeFloor + 1, 8}
			setNamed(t, p, r, at, c.block, c.states)
			before, _ := r.Block(at, 0)
			lo := blockVec(at).Add([3]float32{0.2, 0, 0.2})
			touch := func() bool {
				hi := lo.Add([3]float32{0.6, 1.9, 0.6})
				p.s.tickHazardsFrom(r, o, lo, hi, [3]float32{}, p.s.touching(r, lo, hi))
				b, _ := r.Block(at, 0)
				return b != before
			}
			o.m.SetFireTicks(0)
			if touch() {
				t.Errorf("%s: %s lit without fire", id, c.block)
			}
			o.m.SetFireTicks(100)
			if !touch() {
				t.Errorf("%s: %s stayed unlit", id, c.block)
			}
			o.remove(o.entity)
		})
	}
}

// TestFireAspectLights is what lights blocks clicked with it on BDS 1.26.70: a Fire Aspect sword
// does, a Fire Aspect book does not.
func TestFireAspectLights(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{itemname.IronSword: true, itemname.EnchantedBook: false} {
		if got := ignitesCampfire(ItemStack{Name: name, Count: 1}.WithEnchant(enchantFireAspect, 1)); got != want {
			t.Errorf("%s lights: %v", name, got)
		}
	}
}
