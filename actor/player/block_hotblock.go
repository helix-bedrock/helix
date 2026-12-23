package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
)

// DamageMagma is BDS's ActorDamageCause for standing on a magma block.
const DamageMagma DamageCause = 22

const (
	// hotProbe is how far under the box's bottom BDS centres its search for hurting blocks
	// and looks for the block stood on.
	hotProbe = 0.2
	// magmaDamage is what standing on magma deals each tick, before the hurt time.
	magmaDamage = 1
)

// hotStander is what the hot-block step asks of a player or mob.
type hotStander interface {
	Living
	// skipHotBlock is BDS's skip: the entity's first tick, or riding.
	skipHotBlock() bool
	// standingOn is the block BDS says the entity stands on.
	standingOn(r *world.Region) cube.Pos
	// magmaSafe is BDS's mob check for magma: boots with Frost Walker, fire immunity or
	// sneaking.
	magmaSafe() bool
}

// hotBlockStep matches BDS 1.26.60's hot-block step of an actor's tick, for the box lo..hi:
// when a block with the hurt property lies within a block of the box's bottom (lowered by
// 0.2) and around it, the block the entity stands on picks the damage. Magma, for an entity
// that is not magma safe, marks it as on a hot block (which the pathfinder reads) and hurts
// it 1. The other cause BDS gives here, contact for a cactus or berry bush stood on, is left
// to the contact hazard. It reports the hot-block mark. Runs: the entity's region.
func (s *Host) hotBlockStep(r *world.Region, l hotStander, lo, hi mgl32.Vec3) (onHot bool) {
	if l.Dead() || l.skipHotBlock() || !s.hurtingBlockNear(r, lo, hi) {
		return false
	}
	b, ok := r.Block(l.standingOn(r), 0)
	if !ok || s.reg.Blocks.Name(b) != blockname.Magma || l.magmaSafe() {
		return false
	}
	l.TakeDamage(magmaDamage, DamageSource{Cause: DamageMagma, Block: blockname.Magma})
	return true
}

// hurtingBlockNear is BDS's search: a loaded block with the hurt property in x and z one
// block past the box and in y one block either side of its bottom lowered by 0.2, inside the
// dimension's height.
func (s *Host) hurtingBlockNear(r *world.Region, lo, hi mgl32.Vec3) bool {
	if s.mobs == nil {
		return false
	}
	y := lo[1] - hotProbe
	y0, y1 := hotFloor(y-1), hotFloor(y+1)
	rg := r.Dimension().Range()
	y0, y1 = max(y0, rg.Min()), min(y1, rg.Max())
	x0, x1 := hotFloor(lo[0]-1), hotFloor(hi[0]+1)
	z0, z1 := hotFloor(lo[2]-1), hotFloor(hi[2]+1)
	var cc world.ChunkCache
	// The box, cut along chunk and sub chunk borders (x|15 is the last block of x's chunk):
	// a part whose layer palette holds no hurting block has none in it, so its blocks are
	// read one by one only when the palette has one. Almost every mob stands where none is.
	for cx := x0; cx <= x1; cx = cx | 15 + 1 {
		for cz := z0; cz <= z1; cz = cz | 15 + 1 {
			for sy := y0; sy <= y1; sy = sy | 15 + 1 {
				l, ok := r.CachedLayer(&cc, cube.Pos{cx, sy, cz}, 0)
				if !ok {
					break // the chunk is not loaded: none of its blocks count
				}
				if l == nil {
					// All air: the block every position there reads as.
					if b, _ := r.CachedBlock(&cc, cube.Pos{cx, sy, cz}, 0); s.hurts(b) {
						return true
					}
					continue
				}
				if s.paletteHurts(l) && s.partHurts(l, cx, min(x1, cx|15), sy, min(y1, sy|15), cz, min(z1, cz|15)) {
					return true
				}
			}
		}
	}
	return false
}

// hurts reports whether block b has the hurt property the hot-block search looks for.
func (s *Host) hurts(b uint32) bool { return s.mobs.Blocks.Path(b).Props&path.PropHurts != 0 }

// paletteHurts reports whether layer l's palette holds a block with the hurt property.
func (s *Host) paletteHurts(l *chunk.PalettedStorage) bool {
	p := l.Palette()
	for i := range p.Len() {
		if s.hurts(p.Value(uint16(i))) { //nolint:gosec // palettes hold at most 4096 entries
			return true
		}
	}
	return false
}

// partHurts reports whether a block with the hurt property is in layer l in x0..x1, y0..y1,
// z0..z1, all inside l's sub chunk.
func (s *Host) partHurts(l *chunk.PalettedStorage, x0, x1, y0, y1, z0, z1 int) bool {
	for x := x0; x <= x1; x++ {
		for z := z0; z <= z1; z++ {
			for y := y0; y <= y1; y++ {
				if s.hurts(l.At(uint8(x&15), uint8(y&15), uint8(z&15))) { //nolint:gosec // masked
					return true
				}
			}
		}
	}
	return false
}

func hotFloor(f float32) int { return int(math.Floor(float64(f))) }

// --- Player ---

func (p *Player) skipHotBlock() bool { return p.vehicle != nil }

func (p *Player) magmaSafe() bool {
	return p.frostWalking() || p.FireImmune() || p.Moving(MoveSneaking)
}

// standingOn is BDS's block stood on for the player: the block whose collision meets a flat
// box 0.2 under the player's box and reaches highest, of equally high ones the one whose
// middle is nearest the flat box's, else the block its feet are in.
func (p *Player) standingOn(r *world.Region) cube.Pos {
	feet := p.entity.Position().Sub(mgl32.Vec3{0, posHeight, 0})
	lo, hi := playerBox(p.entity.Position())
	y := lo[1] - hotProbe
	cx, cz := (lo[0]+hi[0])/2, (lo[2]+hi[2])/2
	top, best, at := float32(-math.MaxFloat32), float32(0), world.BlockAt(feet)
	// The block below may reach up into the flat box: a fence is one and a half blocks high.
	for yb := hotFloor(y) - 1; yb <= hotFloor(y); yb++ {
		for x := hotFloor(lo[0]); x <= hotFloor(hi[0]); x++ {
			for z := hotFloor(lo[2]); z <= hotFloor(hi[2]); z++ {
				pos := cube.Pos{x, yb, z}
				b, ok := r.Block(pos, 0)
				if !ok {
					continue
				}
				for _, bx := range p.s.shapes().ForBox(r, pos, b, lo, hi) {
					minX, maxX := float32(x)+bx[0], float32(x)+bx[3]
					minY, maxY := float32(yb)+bx[1], float32(yb)+bx[4]
					minZ, maxZ := float32(z)+bx[2], float32(z)+bx[5]
					if maxX <= lo[0] || minX >= hi[0] || maxZ <= lo[2] || minZ >= hi[2] ||
						y <= minY || y >= maxY || maxY < top {
						continue
					}
					dx, dy, dz := (minX+maxX)/2-cx, (minY+maxY)/2-y, (minZ+maxZ)/2-cz
					if d := dx*dx + dy*dy + dz*dz; maxY > top || d < best {
						top, best, at = maxY, d, pos
					}
				}
			}
		}
	}
	return at
}

// --- Mob ---

func (m *Mob) skipHotBlock() bool { return m.m.FirstTick() || m.m.Vehicle() != behavior.NoID }

func (m *Mob) magmaSafe() bool {
	st, _ := m.m.Equipment(mob.EquipFeet).Data.(ItemStack)
	return hasEnchant(st, enchantFrostWalker) || m.FireImmune() || m.m.Sneaking()
}

func (m *Mob) standingOn(*world.Region) cube.Pos {
	p := m.m.StandingOn()
	return cube.Pos{int(p.X), int(p.Y), int(p.Z)}
}
