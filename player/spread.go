package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Where /spreadplayers of BDS 1.26.70 puts its targets in a column, as measured on the
// running server.

// spreadHeadroom is how far above the free block nothing may hurt who lands there.
const spreadHeadroom = 2

// spreadHurts are the blocks /spreadplayers does not land anyone on or in. Lava is none of
// them: BDS takes it for ground and lands above it.
var spreadHurts = map[string]bool{
	blockname.Water: true, blockname.FlowingWater: true, blockname.Magma: true, blockname.Cactus: true,
	blockname.Fire: true, blockname.SoulFire: true, blockname.Campfire: true, blockname.SoulCampfire: true,
	blockname.WitherRose: true, blockname.SweetBerryBush: true, blockname.PowderSnow: true,
	blockname.EndPortal: true,
}

// SpreadTop is the highest Y /spreadplayers looks from when none is given: the highest block of
// the dimension.
func SpreadTop(d *world.Dimension) int { return d.Range().Max() }

// SpreadSpot is the free block /spreadplayers finds in a column of dimension d, held by r, looking down from
// maxY: solid blocks it starts in are passed, then the block over the next solid one is taken,
// so a Nether roof is looked under. False when there is none, or it is not safe there. A column
// r does not hold (or any with r nil) counts as safe and empty: its free block is over the top
// of the world. Runs: r's owner.
func (s *Host) SpreadSpot(r *world.Region, d *world.Dimension, x, z, maxY int) (int, bool) {
	rng := d.Range()
	if r == nil {
		return rng.Max() + 1, true
	}
	if _, held := r.Block(cube.Pos{x, rng.Min(), z}, 0); !held {
		return rng.Max() + 1, true
	}
	open := maxY > rng.Max()
	for y := min(maxY, rng.Max()); y >= rng.Min(); y-- {
		solid := s.spreadGround(r, cube.Pos{x, y, z})
		if solid && open {
			return y + 1, s.spreadSafe(r, cube.Pos{x, y + 1, z})
		}
		open = open || !solid
	}
	return 0, false
}

// spreadGround reports whether /spreadplayers takes the block at pos for ground: any solid
// block, and lava.
func (s *Host) spreadGround(r *world.Region, pos cube.Pos) bool {
	b, _ := r.Block(pos, 0)
	props := s.reg.Blocks.Properties(b)
	return props.SolidMaterial || props.Material == registry.MaterialLava
}

// spreadSafe reports whether nothing hurts from the ground under the free block to two above
// it, and the block over the free one is not solid.
func (s *Host) spreadSafe(r *world.Region, free cube.Pos) bool {
	top := r.Dimension().Range().Max()
	for y := free[1] - 1; y <= min(free[1]+spreadHeadroom, top); y++ {
		if b, _ := r.Block(cube.Pos{free[0], y, free[2]}, 0); spreadHurts[s.reg.Blocks.Name(b)] {
			return false
		}
	}
	over := cube.Pos{free[0], free[1] + 1, free[2]}
	return over[1] > top || !s.spreadGround(r, over)
}

// SpreadTo lands a target of /spreadplayers at feet in its own dimension, whichever the
// command looked in, as BDS does: a player on its own region, an entity at once. Runs: the
// region that handed the target out.
func (s *Host) SpreadTo(t command.Target, feet mgl32.Vec3) {
	switch t := t.(type) {
	case *Player:
		t.Run(func(p *Player) {
			if p.entity != nil {
				p.Teleport(nil, feet, p.entity.Rotation())
			}
		})
	case EntityTarget:
		t.Teleport(s, nil, feet, t.e.Rotation())
	}
}
