package mob

// typeBlaze is the blaze's identifier.
const typeBlaze = "minecraft:blaze"

// The blaze's own step before it moves, as BDS's blaze has: it hovers towards a height
// above or below its target's head that it picks anew every 100 ticks, and falls slowly
// with no target.
const (
	// blazeOffsetTicks is how long a blaze keeps one height offset.
	blazeOffsetTicks = 100
	// blazeOffsetSpread and blazeOffsetBase make the offset: a normal draw times the spread,
	// plus the base.
	blazeOffsetSpread = 3
	blazeOffsetBase   = 0.5
	// blazeLevel is how near the wanted height counts as there; blazeRise is the speed it
	// climbs or sinks at each tick.
	blazeLevel = 0.05
	blazeRise  = 0.1
	// blazeFall is what a falling blaze with no target keeps of its fall each tick.
	blazeFall = 0.6
)

// blazePreTravel sets a blaze's vertical speed for this tick. Runs before the body moves.
func (m *Mob) blazePreTravel() {
	if m.typ != typeBlaze || m.Dead() {
		return
	}
	if m.blazeTicks--; m.blazeTicks <= 0 {
		m.blazeTicks = blazeOffsetTicks
		m.blazeOffset = m.v.rnd.NextGaussian()*blazeOffsetSpread + blazeOffsetBase
	}
	t := m.rt.Env.Actor(m.v.r, m.target)
	if t == nil {
		if !m.body.OnGround && m.body.Vel.Y < 0 {
			m.body.Vel.Y *= blazeFall
		}
		return
	}
	theirs := t.AttachPos(attachHead).Y
	mine := m.AttachPos(attachHead).Y + m.blazeOffset
	switch d := theirs - mine; {
	case d <= blazeLevel && d >= -blazeLevel:
		m.body.Vel.Y = 0
	case theirs <= mine:
		m.body.Vel.Y = -blazeRise
	default:
		m.body.Vel.Y = blazeRise
	}
}
