package player

import (
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Game events (vibrations) as BDS 1.26.60: the checks every vibration listener
// makes before anything else (_shouldIgnoreVibration):
// sneaking, vibration dampers (wool and carpets, a block component BDS sets at registration) under
// the actor or as the event's block. The world dispatches them (world.Region.PostGameEvent); sculk
// sensors and shriekers hear them (block_sculk.go).

// tagVibrationDamper is the item tag of what swallows vibrations: wool as blocks, slabs, stairs
// and carpets.
const tagVibrationDamper = "minecraft:vibration_damper"

// dampsVibrations reports a vibration damper: a block whose item has the tag for it.
func (s *Host) dampsVibrations(block uint32) bool {
	name := s.reg.Blocks.Name(block)
	if single, ok := singleSlabName(name); ok {
		name = single
	}
	it, ok := s.reg.Items.ByName(name)
	return ok && slices.Contains(it.Tags, tagVibrationDamper)
}

// occludesVibrations reports a block whose shape a vibration cannot pass: every damper but the
// carpets.
func (s *Host) occludesVibrations(block uint32) bool {
	return !attach.Carpet.Of(s.reg.Blocks, block) && s.dampsVibrations(block)
}

// postGameEvent tells the listeners near at about the event, caused by src (a *Player, or nil
// for nothing), about block when hasBlock is set. One that no listener would hear is dropped
// here: every listener so far is a vibration listener. Runs: owner of the region.
func (s *Host) postGameEvent(r *world.Region, id gameevent.ID, at mgl32.Vec3, src *Player, block uint32, hasBlock bool) {
	if s.vibrationIgnored(r, id, src, block, hasBlock) {
		return
	}
	ev := world.GameEvent{ID: int32(id), Pos: at, Block: block, HasBlock: hasBlock}
	if src != nil {
		ev.Source = src
	}
	r.PostGameEvent(ev)
}

// postBlockGameEvent is postGameEvent at the middle of the block at pos, as BDS's block form.
func (s *Host) postBlockGameEvent(r *world.Region, id gameevent.ID, pos cube.Pos, src *Player, block uint32, hasBlock bool) {
	s.postGameEvent(r, id, blockCenter(pos), src, block, hasBlock)
}

// vibrationIgnored is BDS's _shouldIgnoreVibration, by the event's flags.
func (s *Host) vibrationIgnored(r *world.Region, id gameevent.ID, src *Player, block uint32, hasBlock bool) bool {
	flags := id.Flags()
	if flags&gameevent.DampedBlock != 0 && hasBlock && s.dampsVibrations(block) {
		return true
	}
	if src == nil {
		return false
	}
	if flags&gameevent.SneakQuiet != 0 && src.Moving(MoveSneaking) {
		return true
	}
	if flags&gameevent.DampedUnder == 0 {
		return false
	}
	feet := src.feet()
	for _, at := range [...]cube.Pos{shape.StandingOn(feet), world.BlockAt(feet)} {
		if b, ok := r.Block(at, 0); ok && s.dampsVibrations(b) {
			return true
		}
	}
	return false
}

// vibrationSteps is a player's minecraft:game_event_movement_tracking, which BDS gives every mob
// in code (vertical tracking on): moving on the ground, climbing or
// in liquid adds three times the distance moved, and each time it passes the next step an
// entity_move (swim in liquid) is posted at the feet. Players do not flap.
type vibrationSteps struct {
	last    mgl32.Vec3
	walked  float32
	next    float32
	started bool
}

// trackVibrations matches BDS for a player after it
// moved, and BDS's landing (a block's onFallOn posts hit_ground at the feet) and standing on
// sculk (onStandOn). Runs: the player's region.
func (p *Player) trackVibrations(r *world.Region, m *MoveInfo) {
	if p.dead() || p.spectating() {
		return
	}
	feet := p.feet()
	st := &p.steps
	if !st.started {
		st.last, st.next, st.started = feet, 1, true
	}
	if m.OnGround && p.move.fall > 0 {
		p.s.postGameEvent(r, gameevent.HitGround, feet, p, 0, false)
	}
	if m.OnGround {
		p.standOnSculk(r, shape.StandingOn(feet))
	}
	held := p.heldInPlace(r, feet)
	if !m.OnGround && !m.Climbing && !held && !m.InWater {
		return
	}
	d := feet.Sub(st.last)
	vertical := float32(0)
	if m.InWater || m.Climbing || held {
		vertical = 9
	}
	st.walked += float32(math.Sqrt(float64(9*(d[0]*d[0]+d[2]*d[2]) + vertical*d[1]*d[1])))
	st.last = feet
	if st.walked < st.next {
		return
	}
	st.next = float32(math.Floor(float64(st.walked + 1)))
	if m.InWater {
		p.s.postGameEvent(r, gameevent.Swim, feet, p, 0, false)
		return
	}
	p.s.postGameEvent(r, gameevent.EntityMove, feet, p, 0, false)
}

// heldInPlace reports whether the block at the feet counts like ground for movement vibrations.
func (p *Player) heldInPlace(r *world.Region, feet mgl32.Vec3) bool {
	b, ok := r.Block(world.BlockAt(feet), 0)
	return ok && shape.HoldsFeet(p.s.reg.Blocks.Name(b))
}
