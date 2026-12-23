package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Entities that move by physics work their move out in their think step (EntityConfig.Think),
// which in a crowded region runs on idle cores while other entities think: only block reads
// and their own fields. Input then applies the move and does everything that touches the
// world or other entities, one entity at a time in the region's order (EntityConfig.Input). An entity added during this tick's Input
// phase had no think step and works its move out in Input.

// thought is a move worked out in an entity's think step, applied in its Input.
type thought struct {
	pos  mgl32.Vec3
	hitY bool
	ok   bool
	// lava is an XP orb thrown up by lava, whose fizz is played in Input.
	lava bool
	// rest is an item resting on the ground, which does not move this tick.
	rest bool
	// inWater is an item in water, which puts out its fire.
	inWater bool
}

// liftOut is how far up a falling entity whose box is half around pos goes to stand on a
// block it is in, as BDS's move does for a box less than a block deep in one: TNT a piston
// pulled a trapdoor or slab up into ends on top of it, not under it, whatever is above. 0
// when it is in none.
func (s *Host) liftOut(r *world.Region, pos mgl32.Vec3, half float32) float32 {
	lo := mgl32.Vec3{pos[0] - half, pos[1] - half, pos[2] - half}
	hi := mgl32.Vec3{pos[0] + half, pos[1] + half, pos[2] + half}
	var up float32
	var cc world.ChunkCache
	for x := itemFloor(lo[0]); x <= itemFloor(hi[0]); x++ {
		for y := itemFloor(lo[1]); y <= itemFloor(hi[1]); y++ {
			for z := itemFloor(lo[2]); z <= itemFloor(hi[2]); z++ {
				at := cube.Pos{x, y, z}
				b, ok := r.CachedBlock(&cc, at, 0)
				if !ok {
					return 0
				}
				origin := mgl32.Vec3{float32(x), float32(y), float32(z)}
				for _, box := range s.boxesFor(r, at, b, lo, hi) {
					if hi[0] <= origin[0]+box[0]+clipSkin || lo[0] >= origin[0]+box[3]-clipSkin ||
						hi[2] <= origin[2]+box[2]+clipSkin || lo[2] >= origin[2]+box[5]-clipSkin ||
						hi[1] <= origin[1]+box[1]+clipSkin {
						continue
					}
					if deep := origin[1] + box[4] - lo[1]; deep > clipSkin && deep < 1 {
						up = max(up, deep)
					}
				}
			}
		}
	}
	return up
}

// clipSteps moves pos by vel through the blocks' collision axis by axis (y, x, z), the way
// items, XP orbs, TNT and falling blocks move. A side that hits loses its speed; hitY reports
// the vertical one hitting. Runs: a think step or the owner.
func (s *Host) clipSteps(r *world.Region, pos mgl32.Vec3, half float32, vel *mgl32.Vec3) (mgl32.Vec3, bool) {
	hitY := false
	for _, axis := range [...]int{1, 0, 2} {
		if axis == 1 && vel[1] < 0 {
			if up := s.liftOut(r, pos, half); up > 0 {
				pos[1] += up
				hitY = true
				continue
			}
		}
		d := s.clipMove(r, pos, half, axis, vel[axis])
		if d != vel[axis] {
			if axis == 1 {
				hitY = true
			} else {
				vel[axis] = 0
			}
		}
		pos[axis] += d
	}
	return pos, hitY
}
