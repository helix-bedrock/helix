package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/fall"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestEntityTickCounts counts the ticks from the one that adds lit TNT or falling sand to the one
// that ends it. Measured on BDS 1.26.70: TNT out of a dispenser blows up 80 ticks after the one
// that throws it, and sand placed 10 blocks up is gone, a block again, 26 ticks after the one it
// starts to fall in.
func TestEntityTickCounts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		want int64
		// start adds the entity.
		start func(p *Player, r *world.Region)
	}{
		{"TNT", 80, func(p *Player, r *world.Region) {
			b, _ := r.Block(shotFrom, 0)
			p.s.Dispense(r, shotFrom, b)
		}},
		{"sand", 26, func(p *Player, r *world.Region) {
			at := cube.Pos{8, chargeFloor + 11, 8}
			setNamed(t, p, r, at, blockname.Sand, nil)
			b, _ := r.Block(at, 0)
			if !p.s.StartFalling(r, at, b) {
				t.Error("the sand stays")
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, d := shotScene(t, blockname.Tnt)
			table, err := fall.New(p.s.reg.Blocks, func(uint32, cube.Face) bool { return true })
			if err != nil {
				t.Fatal(err)
			}
			p.s.SetFalling(table)
			var e *world.Entity
			var gone func() bool
			// Counted in looks, one a tick: the world's tick jumps on a busy machine.
			ticks := int64(-1)
			waitRegion(t, d, func(r *world.Region) bool {
				if ticks++; ticks == 0 {
					c.start(p, r)
					return false
				}
				for _, o := range r.AppendEntities(nil) {
					switch o := o.Owner().(type) {
					case *PrimedTNT:
						e, gone = o.entity, func() bool { return o.gone }
					case *FallingBlock:
						e, gone = o.entity, func() bool { return o.gone }
					}
				}
				return e != nil && gone() || ticks > 200
			})
			// Each look is before the entities tick, so at what the tick before left.
			if ticks--; ticks != c.want {
				t.Errorf("gone %d ticks after it was added, want %d", ticks, c.want)
			}
		})
	}
}
