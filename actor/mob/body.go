package mob

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix/block/shape"
)

// The mob's body components, around its physics tick, as BDS 1.26.60's movement systems:
// the physics-style components copied into the body (entity's Set.ApplyBody), buoyant
// floating (Set.BeforeMove), block_climber's flags and the block slowdown of cobwebs,
// sweet berry bushes and powder snow.

// effectWeaving is BDS's Weaving effect: a weaving mob is slowed less by cobwebs.
const effectWeaving = 33

// The slowdowns of the blocks a mob is in, per axis, and a cobweb's for a mob with Weaving.
var (
	slowWeb        = physicsVec(shape.SlowWeb)
	slowBerryBush  = physicsVec(shape.SlowBerryBush)
	slowPowderSnow = physicsVec(shape.SlowPowderSnow)
	slowWeaving    = physics.Vec3{X: 0.5, Y: 0.25, Z: 0.5}
)

// physicsVec is v as the entity physics take it.
func physicsVec(v mgl32.Vec3) physics.Vec3 { return physics.Vec3{X: v[0], Y: v[1], Z: v[2]} }

// applyBody copies the physics-style components into the body before its tick. The size
// stays Helix's own (scaled, and a goal's box), and the auto step falls back to the class's
// when the mob has no variable_max_auto_step.
func (m *Mob) applyBody() {
	b := &m.body
	b.LavaSlime = m.class.lavaSlime
	if m.states == nil {
		return
	}
	w, h := b.Width, b.Height
	b.MaxAutoStep = m.class.maxAutoStep()
	// Leather boots count as can_stand_on_powder_snow here too: the mob climbs in it.
	b.PowderSnowWalker = m.climbsPowderSnow()
	_, jumpPrevented := b.LowJumpBlock(physWorld{&m.v})
	m.states.ApplyBody(b, jumpPrevented, m.wasdControlled())
	b.Width, b.Height = w, h
}

// wasdControlled reports a rider steering the mob with its keys (BDS's
// keyboard-controlled flag), which picks variable_max_auto_step's controlled step.
func (m *Mob) wasdControlled() bool { return m.flags.Has(physics.FlagKeyboardControlled) }

// beforeMove runs buoyant before the mob moves.
func (m *Mob) beforeMove() {
	if m.states == nil || m.stateEnv.Self == nil || m.v.r == nil {
		return
	}
	m.states.BeforeMove(&m.stateEnv, liquids{&m.v})
}

// liquids answers buoyant's liquid heights.
type liquids struct{ v *view }

// LiquidHeight matches BDS: the top of the water or lava in the
// block at p, below p when it holds none.
func (l liquids) LiquidHeight(p behavior.Pos) float32 {
	b := l.v.liquid(p)
	switch l.v.blocks.Path(b).Material {
	case path.MaterialWater, path.MaterialLava:
	default:
		return float32(p.Y) - 1
	}
	depth, _ := l.v.blocks.reg.States(b)[statename.LiquidDepth].(int32)
	if depth >= liquidFalling {
		depth = 0
	}
	return float32(p.Y) + 1 - float32(depth)/liquidLevels
}

// blockClimb matches BDS 1.26.60 for a mob with
// minecraft:block_climber: the in and over scaffolding flags, and the in-ascending and
// over-descending flags for powder snow it can stand on (scaffolding counts there only for
// players), from the blocks under the box at its feet and one below. A mob with any of them
// set stops counting its fall, unless the block it is over is powder snow.
func (m *Mob) blockClimb() {
	if m.states == nil || !m.states.BlockClimber || m.v.r == nil {
		return
	}
	box := m.body.Box
	feet := floor32(box.Min.Y)
	in := m.layerHas(box, feet, blockname.Scaffolding)
	over := m.layerHas(box, feet-1, blockname.Scaffolding)
	ascend := m.body.PowderSnowWalker && m.layerHas(box, feet, blockname.PowderSnow)
	descend := m.body.PowderSnowWalker && m.layerHas(box, feet-1, blockname.PowderSnow)
	m.SetFlag(physics.FlagInScaffolding, in)
	m.SetFlag(physics.FlagOverScaffolding, over)
	m.SetFlag(physics.FlagInAscendingBlock, ascend)
	m.SetFlag(flagOverDescendingBlock, descend)
	if (in || over || ascend) && !descend {
		m.body.FallDistance = 0
	}
}

// flagOverDescendingBlock is the actor flag of a mob over a block it can climb down.
const flagOverDescendingBlock = protocol.EntityDataFlagOverDescendingBlock

// layerHas reports a block named name in the cells under the box's x and z at height y.
func (m *Mob) layerHas(box path.Box, y int32, name string) bool {
	for x := floor32(box.Min.X); x <= floor32(box.Max.X); x++ {
		for z := floor32(box.Min.Z); z <= floor32(box.Max.Z); z++ {
			if m.rt.Blocks.reg.Name(m.v.block(path.Pos{X: x, Y: y, Z: z}, 0)) == name {
				return true
			}
		}
	}
	return false
}

// blockSlowdown is BDS 1.26.60's block slowdown after the mob moved: each kind of slowing
// block the shrunk box is in sets its multiplier, or lowers the one already set, unless
// minecraft:block_movement_slowdown_immunity lists every block of that kind it is in. A
// mob with Weaving that a cobweb slows gets the weaker weaving one, unless it is also in a
// berry bush or powder snow, and the wither none. The next move scales by it and stops the mob
// (physics' Slowdown). A slowed mob stops counting its fall, but not in two kinds of slowing
// block at once: BDS asks the last kind that slowed it whether none had before.
func (m *Mob) blockSlowdown() {
	if m.v.r == nil {
		return
	}
	box := m.body.Box
	box.Min = path.Vec3{X: box.Min.X + shape.InsideShrink, Y: box.Min.Y + shape.InsideShrink, Z: box.Min.Z + shape.InsideShrink}
	box.Max = path.Vec3{X: box.Max.X - shape.InsideShrink, Y: box.Max.Y - shape.InsideShrink, Z: box.Max.Z - shape.InsideShrink}
	var slow physics.Vec3
	kinds := 0
	slowed := func(name string, by physics.Vec3) (in, slowed bool) {
		if in, slowed = m.slowBy(&slow, box, name, by); slowed {
			kinds++
		}
		return in, slowed
	}
	_, webbed := slowed(blockname.Web, slowWeb)
	bush, _ := slowed(blockname.SweetBerryBush, slowBerryBush)
	snow, _ := slowed(blockname.PowderSnow, slowPowderSnow)
	if webbed && !bush && !snow && m.HasEffect(effectWeaving) {
		slow = slowWeaving
	}
	if m.class.wither {
		slow, kinds = physics.Vec3{}, 0
	}
	m.body.Slowdown = slow
	if kinds == 1 {
		m.body.FallDistance = 0
	}
}

// slowBy lowers slow to by when the box is in a block named name that the mob is not
// immune to. It reports whether the box is in one (in), and whether that slowed the mob
// (slowed).
func (m *Mob) slowBy(slow *physics.Vec3, box path.Box, name string, by physics.Vec3) (in, slowed bool) {
	immune := true
	for x := floor32(box.Min.X); x <= floor32(box.Max.X); x++ {
		for y := floor32(box.Min.Y); y <= floor32(box.Max.Y); y++ {
			for z := floor32(box.Min.Z); z <= floor32(box.Max.Z); z++ {
				if m.rt.Blocks.reg.Name(m.v.block(path.Pos{X: x, Y: y, Z: z}, 0)) != name {
					continue
				}
				in = true
				immune = immune && m.slowdownImmune(name)
			}
		}
	}
	if !in || immune {
		return in, false
	}
	if *slow == (physics.Vec3{}) {
		*slow = by
	} else {
		*slow = physics.Vec3{X: min(slow.X, by.X), Y: min(slow.Y, by.Y), Z: min(slow.Z, by.Z)}
	}
	return true, true
}

// slowdownImmune reports that the mob's block_movement_slowdown_immunity lists the block.
func (m *Mob) slowdownImmune(name string) bool {
	si := m.states
	if si == nil || si.SlowdownImmunity == nil {
		return false
	}
	return slices.ContainsFunc(si.SlowdownImmunity.Blocks, func(d string) bool { return ns(d) == name })
}
