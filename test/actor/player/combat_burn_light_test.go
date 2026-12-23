package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestBurningZombieLightsCandles stands a zombie on an unlit candle, candle cake and campfire:
// each lights once the zombie burns, as measured on BDS 1.26.70, and not before.
func TestBurningZombieLightsCandles(t *testing.T) {
	t.Parallel()
	for _, id := range []string{entityname.Zombie, entityname.ArmorStand} {
		burningLights(t, id)
	}
}

// burningLights checks that a burning mob of type id lights a candle, a candle cake and a
// campfire, and a cold one none of them.
func burningLights(t *testing.T, id string) {
	t.Helper()
	w := playertest.OpenFloor(t)
	for x, c := range []struct {
		block  string
		states map[string]any
	}{
		{blockname.Candle, map[string]any{statename.Lit: uint8(0), statename.Candles: int32(0)}},
		{blockname.CandleCake, map[string]any{statename.Lit: uint8(0)}},
		{blockname.Campfire, map[string]any{statename.Extinguished: uint8(1)}},
	} {
		o := w.Settled(t, id)
		m := playertest.Mob(o)
		w.Run(func(r *world.Region) {
			at := cube.Pos{2 + 4*x, playertest.FloorY + 1, 8}
			w.Set(t, r, at, c.block, c.states)
			before, _ := r.Block(at, 0)
			lo := mgl32.Vec3{float32(at[0]) + 0.2, float32(at[1]), float32(at[2]) + 0.2}
			touch := func() bool {
				m.Touch(r, lo, lo.Add(mgl32.Vec3{0.6, 1.9, 0.6}))
				b, _ := r.Block(at, 0)
				return b != before
			}
			m.Brain.SetFireTicks(0)
			if touch() {
				t.Errorf("%s: %s lit without fire", id, c.block)
			}
			m.Brain.SetFireTicks(100)
			if !touch() {
				t.Errorf("%s: %s stayed unlit", id, c.block)
			}
			o.Remove()
		})
	}
}
