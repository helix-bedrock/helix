package player

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/vehicle"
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
	if s.vibrationIgnored(r, id, src.footing(), block, hasBlock) {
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

// footing is where what causes a vibration stands and whether it sneaks; the zero value is a
// cause that stands nowhere.
type footing struct {
	feet            mgl32.Vec3
	known, sneaking bool
}

// footing is where the player stands, nowhere for nil.
func (p *Player) footing() footing {
	if p == nil {
		return footing{}
	}
	return footing{feet: p.feet(), known: true, sneaking: p.Moving(MoveSneaking)}
}

// postEntityGameEvent is postGameEvent for one of an entity that is no player, at its feet.
func (s *Host) postEntityGameEvent(r *world.Region, id gameevent.ID, feet mgl32.Vec3, src any) {
	if r == nil || s.vibrationIgnored(r, id, footing{feet: feet, known: true}, 0, false) {
		return
	}
	r.PostGameEvent(world.GameEvent{ID: int32(id), Pos: feet, Source: src})
}

// vehicleHeard posts the game events of a boat's or minecart's tick.
func (s *Host) vehicleHeard(r *world.Region, v any, n *vehicle.Noise, feet mgl32.Vec3, up float32, on vehicle.Footing) {
	landed, way := n.Moved(feet, up, on)
	if landed {
		s.postEntityGameEvent(r, gameevent.HitGround, feet, v)
	}
	if way != 0 {
		s.postEntityGameEvent(r, way, feet, v)
	}
}

// vibrationIgnored is BDS's _shouldIgnoreVibration, by the event's flags.
func (s *Host) vibrationIgnored(r *world.Region, id gameevent.ID, on footing, block uint32, hasBlock bool) bool {
	flags := id.Flags()
	if flags&gameevent.DampedBlock != 0 && hasBlock && s.dampsVibrations(block) {
		return true
	}
	if !on.known {
		return false
	}
	if flags&gameevent.SneakQuiet != 0 && on.sneaking {
		return true
	}
	if flags&gameevent.DampedUnder == 0 {
		return false
	}
	for _, at := range [...]cube.Pos{shape.StandingOn(on.feet), world.BlockAt(on.feet)} {
		if b, ok := r.Block(at, 0); ok && s.dampsVibrations(b) {
			return true
		}
	}
	return false
}

// trackVibrations matches BDS for a player after it
// moved: its minecraft:game_event_movement_tracking, which every mob has too
// (gameevent.Steps), BDS's landing (a block's onFallOn posts hit_ground at the feet) and standing on
// sculk (onStandOn). Runs: the player's region.
func (p *Player) trackVibrations(r *world.Region, m *MoveInfo) {
	if p.dead() || p.spectating() {
		return
	}
	feet := p.feet()
	p.steps.Start(feet)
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
	if !p.steps.Moved(feet, m.InWater || m.Climbing || held) {
		return
	}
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
