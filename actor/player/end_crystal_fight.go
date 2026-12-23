package player

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// What the dragon fight's respawn does with end crystals, matching BDS: it finds the four
// crystals on the exit portal, points their beams, builds pillar crystals that cannot be
// hurt until the dragon is back, and blows the four up at the end. The calls run on the
// region that owns the crystal's chunk.

// The saved keys of a crystal's beam target, as BDS saves them.
const (
	crystalBeamXKey = "BlockTargetX"
	crystalBeamYKey = "BlockTargetY"
	crystalBeamZKey = "BlockTargetZ"
)

// respawnCrystalPower is the explosion of each of the four respawn crystals once the
// dragon is back: no fire and no broken blocks.
const respawnCrystalPower = 6

// FoundCrystal is an end crystal the dragon fight found: its unique ID and where it is.
type FoundCrystal struct {
	ID  int64
	Pos mgl32.Vec3
}

// beam returns the crystal's beam target, if it has one.
func (c *EndCrystal) beam() (protocol.BlockPos, bool) {
	x, okX := c.saved[crystalBeamXKey].(int32)
	y, okY := c.saved[crystalBeamYKey].(int32)
	z, okZ := c.saved[crystalBeamZKey].(int32)
	return protocol.BlockPos{x, y, z}, okX && okY && okZ
}

// setBeam points the crystal's beam at target, or takes it away with nil, and shows it.
func (c *EndCrystal) setBeam(target *protocol.BlockPos) {
	if c.saved == nil {
		c.saved = map[string]any{}
	}
	if target == nil {
		delete(c.saved, crystalBeamXKey)
		delete(c.saved, crystalBeamYKey)
		delete(c.saved, crystalBeamZKey)
	} else {
		c.saved[crystalBeamXKey], c.saved[crystalBeamYKey], c.saved[crystalBeamZKey] = target[0], target[1], target[2]
	}
	if c.entity == nil {
		return
	}
	var at protocol.BlockPos
	if target != nil {
		at = *target
	}
	c.entity.Send(actorData(c.entity.RuntimeID(), protocol.EntityMetadata{protocol.EntityDataKeyBlockTarget: at}))
}

// endCrystalAt finds the live crystal with unique ID id near at.
func (s *Host) endCrystalAt(r *world.Region, id int64, at mgl32.Vec3) *EndCrystal {
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, at[0]-crystalSize, at[2]-crystalSize, at[0]+crystalSize, at[2]+crystalSize)
	for _, e := range sc.list {
		if c, ok := e.Owner().(*EndCrystal); ok && !c.gone && e.UniqueID() == id {
			return c
		}
	}
	return nil
}

// EndCrystalsIn appends to dst the live end crystals whose boxes overlap lo to hi.
// Runs: the region.
func (s *Host) EndCrystalsIn(r *world.Region, dst []FoundCrystal, lo, hi mgl32.Vec3) []FoundCrystal {
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, lo[0]-crystalSize, lo[2]-crystalSize, hi[0]+crystalSize, hi[2]+crystalSize)
	for _, e := range sc.list {
		c, ok := e.Owner().(*EndCrystal)
		if !ok || c.gone || c.exploding {
			continue
		}
		bl, bh, ok := c.BlastBox()
		if !ok || bh[0] <= lo[0] || bl[0] >= hi[0] || bh[1] <= lo[1] || bl[1] >= hi[1] || bh[2] <= lo[2] || bl[2] >= hi[2] {
			continue
		}
		dst = append(dst, FoundCrystal{ID: e.UniqueID(), Pos: e.Position()})
	}
	return dst
}

// SetEndCrystalState points the beam of the crystal id near at to target (nil for none)
// and makes it invulnerable or not. Runs: the region.
func (s *Host) SetEndCrystalState(r *world.Region, id int64, at mgl32.Vec3, target *protocol.BlockPos, invulnerable bool) {
	if c := s.endCrystalAt(r, id, at); c != nil {
		c.invulnerable = invulnerable
		if old, had := c.beam(); had != (target != nil) || target != nil && old != *target {
			c.setBeam(target)
		}
	}
}

// BlowEndCrystal blows the respawn crystal id near at up as the dragon comes back: its
// beam goes, power 6 with no fire and no broken blocks, and it is gone. Runs: the region.
func (s *Host) BlowEndCrystal(r *world.Region, id int64, at mgl32.Vec3) {
	c := s.endCrystalAt(r, id, at)
	if c == nil {
		return
	}
	c.setBeam(nil)
	c.gone = true
	x := NewExplosion(c.entity.Position(), respawnCrystalPower)
	x.Source, x.Cause, x.Kind, x.BreaksBlocks = c.entity, DamageEntityExplosion, ExplosionEndCrystal, false
	s.Explode(r, x)
	c.entity.Remove()
}

// SpawnRespawnCrystal spawns the crystal on top of a pillar the dragon's respawn built
// again: base showing, turned a random way, beam at target and invulnerable until the
// dragon is back. Runs: the region.
func (s *Host) SpawnRespawnCrystal(r *world.Region, feet mgl32.Vec3, target protocol.BlockPos) FoundCrystal {
	yaw := rand.Float32() * 360 //nolint:gosec // gameplay randomness
	saved := map[string]any{
		crystalShowBottomKey: uint8(1),
		crystalBeamXKey:      target[0], crystalBeamYKey: target[1], crystalBeamZKey: target[2],
	}
	c := s.spawnEndCrystal(r.Dimension(), feet, world.Rotation{Yaw: yaw, HeadYaw: yaw}, saved)
	c.invulnerable = true
	return FoundCrystal{ID: c.entity.UniqueID(), Pos: feet}
}

// ExplodeAt is an explosion of the dragon fight's: radius power at pos, no fire, blocks
// broken. End crystals it sets off go off within it, as in BDS where a hurt crystal is
// destroyed at once: the respawn builds a pillar again the next tick, and the old crystal
// must be gone by then. Runs: the region.
func (s *Host) ExplodeAt(r *world.Region, pos mgl32.Vec3, power float32) {
	s.Explode(r, NewExplosion(pos, power))
	reach := 2*power + blastReach
	for _, e := range r.AppendEntitiesIn(nil, pos[0]-reach, pos[2]-reach, pos[0]+reach, pos[2]+reach) {
		if c, ok := e.Owner().(*EndCrystal); ok && c.exploding && !c.gone {
			c.explode(r, e)
		}
	}
}

// DragonGrowl plays the ender dragon's growl at pos, with no dragon there, as the fight's
// respawn does. Runs: the region.
func (s *Host) DragonGrowl(r *world.Region, pos mgl32.Vec3) {
	r.Broadcast(world.BlockAt(pos), soundEvent{name: packet.SoundEventMad, pos: pos, extra: -1, entity: entityname.EnderDragon}.packet(), nil)
}
