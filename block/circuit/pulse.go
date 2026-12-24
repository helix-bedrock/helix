package circuit

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/redstone"
	"github.com/helix-bedrock/world/cube"
)

const (
	// targetSpan is the distance from the centre of a face to its corner.
	targetSpan = float32(math.Sqrt2 / 2)
	// targetSteps is what a hit at the very centre of a face works out to, before the
	// signal's top of 15 caps it.
	targetSteps = 16
	// targetEdge is how close to the largest of the three distances a distance counts as
	// the same, BDS's float epsilon.
	targetEdge = 1.1920929e-07
)

// targetOffCentre is how far a hit is from the centre of the face it landed on. The face is
// the axis it is furthest along, so that axis is left out. BDS takes the first two others:
// on an edge or corner, where axes tie, that leaves fewer.
func targetOffCentre(pos cube.Pos, hit mgl32.Vec3) float32 {
	d := [3]float32{hit[0] - float32(pos[0]) - 0.5, hit[1] - float32(pos[1]) - 0.5, hit[2] - float32(pos[2]) - 0.5}
	far := max(abs32(d[0]), abs32(d[1]), abs32(d[2]))
	var left [2]float32
	n := 0
	for _, v := range d {
		if abs32(far-abs32(v)) > targetEdge {
			left[n] = v
			n++
		}
	}
	if n == 0 {
		left[0] = d[1]
	}
	return float32(math.Sqrt(float64(left[0]*left[0] + left[1]*left[1])))
}

// TargetSignal is the power a hit gives: 15 near the centre of a face, always at least 1.
func TargetSignal(pos cube.Pos, hit mgl32.Vec3) int32 {
	power := int32((targetSpan - targetOffCentre(pos, hit)) * targetSteps / targetSpan)
	return min(max(power, 1), fullPower)
}

// HitTarget is a projectile landing at hit on the target block at pos, as in BDS:
// power by how near the centre, for longer if it was an arrow or trident. A hit while it is on starts the wait again. A player's hand does nothing to a
// target in BDS. It reports the power, 0 if the block is not a target. Runs: owner of the region.
func (t *Ticker) HitTarget(r *world.Region, pos cube.Pos, hit mgl32.Vec3, arrow bool) int32 {
	block, ok := r.Block(pos, 0)
	if !ok || t.kind(block) != kindTarget {
		return 0
	}
	power := TargetSignal(pos, hit)
	c, p := t.circuitOf(r), toPos(pos)
	c.sys.Remove(p)
	if comp := c.sys.Create(p, redstone.KindProducer, redstone.NoFace); comp != nil {
		comp.SetStrength(power)
		comp.SetAllowUp(true)
	}
	conf := &t.settings.Get().Target
	wait := conf.Ticks
	if arrow {
		wait = conf.ArrowTicks
	}
	r.CancelTick(pos, block)
	r.ScheduleTick(pos, block, wait, 0)
	return power
}

// targetTick makes a target an ordinary conducting block again when its wait is over.
func (t *Ticker) targetTick(r *world.Region, pos cube.Pos) {
	c, p := t.circuitOf(r), toPos(pos)
	c.sys.Remove(p)
	targetConducts(c, p)
}

// targetConducts makes the target at p what BDS has while it is not hit: a block that
// carries power on like any solid block, which wire joins from every side. Its role is a
// consumer's (targetIdleRole), not a powered block's.
func targetConducts(c *regionCircuit, p redstone.Pos) {
	if comp := c.sys.Create(p, redstone.KindPowered, redstone.NoFace); comp != nil {
		comp.SetAnyDirection(true)
		comp.SetRole(targetIdleRole)
	}
}

// targetIdleRole is the role of a target while no hit makes it give power: a block power
// is put into, as redstone players describe it.
const targetIdleRole = redstone.RoleConsumer

// lecternComponent makes the lectern's producer.
func (t *Ticker) lecternComponent(c *regionCircuit, p redstone.Pos, states map[string]any) {
	if comp := c.sys.Create(p, redstone.KindProducer, redstone.Down); comp != nil {
		comp.SetStrength(onOff(bitState(states, statename.PoweredBit)))
		comp.SetAttach(true)
	}
}

// PulseLectern is a page turned on the lectern at pos: a short pulse of full power, from the
// next redstone tick. False if the block is not a lectern. Runs: owner of the region.
func (t *Ticker) PulseLectern(r *world.Region, pos cube.Pos) bool {
	block, ok := r.Block(pos, 0)
	if !ok || t.kind(block) != kindLectern {
		return false
	}
	r.ScheduleTick(pos, block, 1, 0)
	return true
}

// lecternTick waits for a redstone tick, then flips the lectern: turning on gives full power
// and asks for the tick that turns it off.
func (t *Ticker) lecternTick(c *regionCircuit, pos cube.Pos, block uint32) {
	if c.sys.SignalTick() {
		c.r.ScheduleTick(pos, block, 1, 0)
		return
	}
	on := !bitState(t.blocks.States(block), statename.PoweredBit)
	if comp := c.sys.Component(toPos(pos), redstone.KindProducer); comp != nil {
		comp.SetStrength(onOff(on))
	}
	next := t.With(block, statename.PoweredBit, flag(on))
	t.setByCircuit(c, pos, next)
	if on {
		c.r.ScheduleTick(pos, next, 1, 0)
	}
}

// Lightning rods as BDS 1.26.60 runs them: the producer made on place (the
// direction the rod points away from, powered to the block it stands on, 15
// while powered_bit is set), a strike and the tick that ends it.
const (
	// rodPowerTicks is how long a struck rod gives power.
	rodPowerTicks = 8
)

// isRodName reports whether name is a lightning rod: plain, any oxidation, waxed or not.
func isRodName(name string) bool { return blockfamily.LightningRod.Has(name) }

// rodComponent makes the rod's producer: attached to the block it stands on, wire may run up
// past it, 15 while powered.
func (t *Ticker) rodComponent(c *regionCircuit, p redstone.Pos, states map[string]any) {
	dir := faceFromIndex(intState(states, statename.FacingDirection)).Opposite()
	if comp := c.sys.Create(p, redstone.KindProducer, dir); comp != nil {
		comp.SetStrength(onOff(bitState(states, statename.PoweredBit)))
		comp.SetAttach(true)
		comp.SetAllowUp(true)
	}
}

// StrikeRod is lightning striking the rod at pos, as in BDS: it turns on, gives
// full power and turns off 8 ticks later; a second strike starts the wait again. False if the
// block is not a rod. Runs: owner of the region.
func (t *Ticker) StrikeRod(r *world.Region, pos cube.Pos) bool {
	block, ok := r.Block(pos, 0)
	if !ok || t.kind(block) != kindRod {
		return false
	}
	r.CancelTick(pos, block)
	c := t.circuitOf(r)
	on := t.With(block, statename.PoweredBit, flag(true))
	t.setByCircuit(c, pos, on)
	if comp := c.sys.Component(toPos(pos), redstone.KindProducer); comp != nil {
		comp.SetStrength(fullPower)
	}
	r.ScheduleTick(pos, on, rodPowerTicks, 0)
	return true
}

// rodTick turns a struck rod off.
func (t *Ticker) rodTick(r *world.Region, pos cube.Pos, block uint32) {
	c := t.circuitOf(r)
	t.setByCircuit(c, pos, t.With(block, statename.PoweredBit, flag(false)))
	if comp := c.sys.Component(toPos(pos), redstone.KindProducer); comp != nil {
		comp.SetStrength(0)
	}
}

// RodSupport is the block a rod at pos with block's state stands on: the one behind where it
// points, which BDS's strike cleans of oxidation.
func RodSupport(states map[string]any, pos cube.Pos) cube.Pos {
	f, _ := states[statename.FacingDirection].(int32)
	if f < 0 || f > int32(cube.FaceEast) {
		f = int32(cube.FaceUp)
	}
	return pos.Side(cube.Face(f).Opposite())
}
