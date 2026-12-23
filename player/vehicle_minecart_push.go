package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// pushes is what touches the cart: players walking into it push it (as BDS, from the
// player's side), and it pushes other carts it runs into along its rail.
func (m *Minecart) pushes(r *world.Region, e *world.Entity, pos mgl32.Vec3) {
	lo, hi := cartBox(pos)
	along := m.pushAlong(r, pos)
	m.near = r.AppendEntitiesIn(m.near[:0], pos[0]-cartScan, pos[2]-cartScan, pos[0]+cartScan, pos[2]+cartScan)
	for _, o := range m.near {
		if o == e {
			continue
		}
		switch owner := o.Owner().(type) {
		case *Player:
			if owner == m.rider() || owner.dead() || owner.spectating() {
				continue
			}
			pLo, pHi, _, ok := m.s.EntityBox(o)
			if !ok || !overlaps(lo.Sub(mgl32.Vec3{cartPushReach, 0, cartPushReach}), hi.Add(mgl32.Vec3{cartPushReach, 0, cartPushReach}), pLo, pHi) {
				continue
			}
			at := o.Position()
			if v, ok := cartPushVec(pos, mgl32.Vec3{at[0], pos[1], at[2]}); ok {
				m.vel = m.vel.Sub(v)
			}
		case *Minecart:
			oLo, oHi := cartBox(o.Position())
			if owner.gone || !overlaps(lo.Sub(along), hi.Add(along), oLo, oHi) {
				continue
			}
			owner.pushedBy(m, pos)
		}
	}
}

// pushAlong is how far along its rail the cart pushes others: nothing on a curve or off
// rails.
func (m *Minecart) pushAlong(r *world.Region, pos mgl32.Vec3) mgl32.Vec3 {
	at := world.BlockAt(pos)
	if !m.s.railBlock(r, at) && m.s.railBlock(r, at.Side(cube.FaceDown)) {
		at = at.Side(cube.FaceDown)
	}
	b, ok := r.Block(at, 0)
	if !ok || !isRailName(m.s.reg.Blocks.Name(b)) {
		return mgl32.Vec3{}
	}
	switch railDir(m.s.reg.Blocks.States(b)) {
	case 1, 2, 3:
		return mgl32.Vec3{cartPushAlong, 0, 0}
	case 0, 4, 5:
		return mgl32.Vec3{0, 0, cartPushAlong}
	}
	return mgl32.Vec3{}
}

func overlaps(aLo, aHi, bLo, bHi mgl32.Vec3) bool {
	return aHi[0] > bLo[0] && aLo[0] < bHi[0] && aHi[1] > bLo[1] && aLo[1] < bHi[1] && aHi[2] > bLo[2] && aLo[2] < bHi[2]
}

// cartPushVec is the legacy_minecart push between two positions: BDS's direction, scaled
// down within a block.
func cartPushVec(self, other mgl32.Vec3) (mgl32.Vec3, bool) {
	d := mgl32.Vec3{other[0] - self[0], 0, other[2] - self[2]}
	d2 := d.Dot(d)
	if d2 < cartPushMin {
		return mgl32.Vec3{}, false
	}
	length := float32(math.Sqrt(float64(d2)))
	return d.Mul(min(1, 1/length) / length * cartPush), true
}

// pushedBy is PushableComponent's minecart rule between carts: only when they meet along
// the way this one faces, and then they mostly share their speed.
func (m *Minecart) pushedBy(o *Minecart, oPos mgl32.Vec3) {
	pos := m.entity.Position()
	v, ok := cartPushVec(pos, oPos)
	if !ok {
		return
	}
	yaw := float64(m.entity.Rotation().Yaw) * math.Pi / 180
	dir := v.Normalize()
	if abs32(dir[0]*float32(math.Cos(yaw))+dir[2]*float32(math.Sin(yaw))) < cartPushAligned {
		return
	}
	m.vel[0], m.vel[2] = m.vel[0]*cartPushKeep, m.vel[2]*cartPushKeep
	o.vel[0], o.vel[2] = o.vel[0]*cartPushKeep, o.vel[2]*cartPushKeep
	avgX, avgZ := (m.vel[0]+o.vel[0])/2, (m.vel[2]+o.vel[2])/2
	m.vel[0] += avgX - v[0]
	m.vel[2] += avgZ - v[2]
	o.vel[0] += avgX + v[0]
	o.vel[2] += avgZ + v[2]
}
