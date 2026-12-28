package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// born is the event of a mob born to parents.
const born = "minecraft:entity_born"

// fieldSide is the side of the field the animals stand on, in blocks: the rabbit looks at a few random
// spots far around it at a time.
const fieldSide = 16

// TestAnimalsEatBlocks checks that a rabbit bites a stage off the carrots it finds, and that a sheep
// eats the grass of the block it stands on, which its file calls by an old name.
func TestAnimalsEatBlocks(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		animal, ground, plant string
		state                 map[string]any
		// eaten is what the block that changes is called afterwards.
		eaten string
	}{
		{animal: entityname.Rabbit, ground: blockname.Farmland, state: map[string]any{statename.MoisturizedAmount: int32(7)}, plant: blockname.Carrots, eaten: blockname.Carrots},
		{animal: entityname.Sheep, ground: blockname.GrassBlock, plant: blockname.Air, eaten: blockname.Dirt},
	} {
		t.Run(c.animal, func(t *testing.T) {
			t.Parallel()
			w := playertest.OpenFloor(t)
			feet := w.Player.Entity().Position().Add(mgl32.Vec3{1.5, 0, 0})
			w.HostIn.Rules().MobGriefing = true
			*w.HostIn.Farm = farm.NewTicker(regtest.Vanilla(t), nil, nil)
			was := map[cube.Pos]uint32{}
			w.Run(func(r *world.Region) {
				for i := range fieldSide * fieldSide {
					ground := cube.Pos{i % fieldSide, playertest.FloorY, i / fieldSide}
					w.Set(t, r, ground, c.ground, c.state)
					if c.plant != blockname.Air {
						w.Set(t, r, ground.Side(cube.FaceUp), c.plant, map[string]any{statename.Growth: int32(7)})
					}
					for _, at := range [...]cube.Pos{ground, ground.Side(cube.FaceUp)} {
						was[at], _ = r.Block(at, 0)
					}
				}
			})
			w.Run(func(*world.Region) {
				m, _ := w.Host.SpawnMobEvent(w.Dim, c.animal, feet, 0, born) // a lamb is hungrier
				playertest.Mob(m).Brain.SetPersistent()
			})
			w.Wait(t, func(r *world.Region) bool {
				for at, before := range was {
					if now, ok := r.Block(at, 0); ok && now != before && w.Blocks.Name(now) == c.eaten {
						return true
					}
				}
				return false
			})
		})
	}
}
