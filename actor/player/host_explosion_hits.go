package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// How an explosion hurts and pushes what it reaches.
const (
	// damageMultiplier is in BDS's damage: ((impact^2+impact)/2*7*2r+1)*scale.
	damageMultiplier = 7
	// noDamageScale is the damage scale under which an explosion hurts nothing.
	noDamageScale = 0.00001
	// clipLimit is how many blocks a ray of exposure walks before it gives up.
	clipLimit = 200
	// exposureLift raises every ray of exposure above its row of the box, in blocks.
	exposureLift = 0.1
)

// Exploded is a block type's answer to an explosion taking it (BDS's onExploded), called
// after its drops are worked out and before it is removed. Vanilla's TNT lights here.
type Exploded interface {
	Exploded(s *Host, r *world.Region, pos cube.Pos, block uint32, e *Explosion)
}

// Blastable is an entity an explosion reaches: the [world.Entity]'s Owner.
type Blastable interface {
	// BlastBox is the entity's box, false if explosions pass it by.
	BlastBox() (lo, hi mgl32.Vec3, ok bool)
	// BlastHit is the damage it takes. Called even for 0 damage.
	BlastHit(damage float32, src DamageSource)
	// BlastPush adds to its speed.
	BlastPush(push mgl32.Vec3)
}

// blastEntities hurts and pushes what is near, the source excepted.
func (s *Host) blastEntities(r *world.Region, e *Explosion, underwater bool) {
	reach := 2*e.Radius + blastReach
	x0, x1 := blastEdge(e.Pos[0]-reach), blastEdge(e.Pos[0]+reach)
	y0, y1 := blastEdge(e.Pos[1]-reach), blastEdge(e.Pos[1]+reach)
	z0, z1 := blastEdge(e.Pos[2]-reach), blastEdge(e.Pos[2]+reach)
	center := e.center()
	for _, o := range r.AppendEntitiesIn(nil, x0, z0, x1, z1) {
		target, ok := o.Owner().(Blastable)
		if !ok || o == e.Source {
			continue
		}
		lo, hi, ok := target.BlastBox()
		if !ok || hi[0] < x0 || lo[0] > x1 || hi[1] < y0 || lo[1] > y1 || hi[2] < z0 || lo[2] > z1 {
			continue
		}
		s.blastEntity(r, e, o, target, center, lo, hi, underwater)
	}
}

// center is where how far others are is measured from: Pos for a blast of no entity, else the entity's
// eyes. As measured on BDS 1.26.70, a creeper's blast is weaker at its feet than at its eyes.
func (e *Explosion) center() mgl32.Vec3 {
	switch {
	case e.SourceAt != nil:
		return *e.SourceAt
	case e.Source != nil:
		return blastAim(e.Source)
	}
	return e.Pos
}

func blastEdge(f float32) float32 { return float32(math.Floor(float64(f))) }

// blastEntity is one entity's damage and knockback. Players are measured from their
// position, anything else from the near side of its box.
func (s *Host) blastEntity(r *world.Region, e *Explosion, o *world.Entity, target Blastable, center, lo, hi mgl32.Vec3, underwater bool) {
	pos := o.Position()
	dist := mgl32.Vec3{pos[0] - center[0], lo[1] - center[1], pos[2] - center[2]}.Len()
	if _, player := o.Owner().(*Player); !player {
		dist = max(0, dist-(hi[0]-lo[0])/2)
	}
	reach := 2 * e.Radius
	if dist/reach > 1 {
		return
	}
	impact := (1 - dist/reach) * s.exposure(r, e.Pos, lo, hi) * e.KnockbackScale
	hurts, damage := e.damageAt(impact, reach, underwater)
	var push mgl32.Vec3
	dir := blastAim(o).Sub(e.Pos)
	if l := dir.Len(); l >= minSpeed && impact != 0 {
		push = dir.Mul(impact / l)
	}
	if s.game.explosionHitEv.Has() {
		p, _ := o.Owner().(*Player)
		ev := ExplosionHitEvent{Region: r, Explosion: e, Entity: o, Player: p, Hurts: hurts, Damage: damage, Push: push}
		s.game.explosionHitEv.fire(&ev)
		if ev.Cancelled() {
			return
		}
		hurts, damage, push = ev.Hurts, ev.Damage, ev.Push
	}
	if hurts {
		src := DamageSource{Cause: e.Cause}
		switch {
		case e.Attacker != nil:
			src = DamageSource{Cause: DamageEntityExplosion, Attacker: e.Attacker}
		case e.Source != nil:
			// A creeper's blast is a mob's hurt, which the difficulty scales.
			if m, ok := e.Source.Owner().(*Mob); ok {
				src.Mob = m.m.Type()
				src.MobPowered = m.m.Flag(flagPowered)
			}
		case e.Shooter != nil:
			src.Mob = e.Shooter.m.Type()
		}
		src.blastBy = e.blastBy()
		if _, ok := o.Owner().(*Projectile); ok && e.actorless() {
			// A projectile tells the two apart (Projectile.BlastHit).
			src = DamageSource{Cause: DamageBlockExplosion}
		}
		// As measured on BDS 1.26.70, a TNT cart's blast only pushes.
		if e.Source != nil && e.Attacker == nil && e.Kind != ExplosionTNTMinecart {
			src.Blast = e
		}
		if m, ok := o.Owner().(*Mob); !ok || e.Shooter == nil || !m.isWither() || !e.Shooter.isWither() {
			target.BlastHit(damage, src)
		}
	}
	if push != (mgl32.Vec3{}) {
		target.BlastPush(push)
	}
	if e.NegatesFallDamage {
		clearFall(o)
		if p, ok := o.Owner().(*Player); ok && e.launches {
			p.move.wind.launch(o.Position()[1])
		}
	}
}

// blastAim is the point of an entity a blast's push goes through: the eye height of a player or mob
// above its feet, not ahead of them where an animal's eyes are, as measured on BDS 1.26.70, and the
// position of anything else.
func blastAim(o *world.Entity) mgl32.Vec3 {
	switch t := o.Owner().(type) {
	case *Player:
		return t.EyePosition()
	case *Mob:
		return o.Position().Add(mgl32.Vec3{0, t.m.EyeHeight(), 0})
	}
	return o.Position()
}

// damageAt is the explosion's damage to an entity it reaches with impact, reach being twice
// its radius: fixed, or BDS's formula, none from a source under water unless allowed.
// hurts is false when the damage scale is too small to hurt at all.
func (e *Explosion) damageAt(impact, reach float32, underwater bool) (hurts bool, damage float32) {
	if float32(math.Abs(float64(e.DamageScale))) <= noDamageScale {
		return false, 0
	}
	damage = float32(e.FixedDamage)
	if !e.HasFixedDamage {
		damage = ((impact*impact+impact)/2*damageMultiplier*reach + 1) * e.DamageScale
	}
	if e.Source != nil && underwater && !e.AllowUnderwater {
		damage = 0
	}
	return true, damage
}

// clearFall takes away the fall distance of a player or mob, so it lands unhurt.
func clearFall(o *world.Entity) {
	switch t := o.Owner().(type) {
	case *Player:
		t.move.fall = 0
	case *Mob:
		t.m.Body().FallDistance = 0
	}
}

// exposure is the share of rays from a grid in the box that reach the explosion. As on BDS 1.26.70,
// the rows of the grid start exposureLift above the box's bottom.
func (s *Host) exposure(r *world.Region, at, lo, hi mgl32.Vec3) float32 {
	if lo[0] <= at[0] && at[0] <= hi[0] && lo[1] <= at[1] && at[1] <= hi[1] && lo[2] <= at[2] && at[2] <= hi[2] {
		return 1
	}
	size := hi.Sub(lo)
	stepX, stepY, stepZ := exposureStep(size[0]), exposureStep(size[1]), exposureStep(size[2])
	offX, offZ := exposureOffset(stepX), exposureOffset(stepZ)
	var clear, total int
	for fx := float32(0); fx <= 1; fx += stepX {
		for fy := float32(0); fy <= 1; fy += stepY {
			for fz := float32(0); fz <= 1; fz += stepZ {
				from := mgl32.Vec3{size[0]*fx + lo[0] + offX, size[1]*fy + lo[1] + exposureLift, size[2]*fz + lo[2] + offZ}
				if !s.rayBlocked(r, from, at) {
					clear++
				}
				total++
			}
		}
	}
	return float32(clear) / float32(total)
}

func exposureStep(size float32) float32 { return 1 / (size + size + 1) }

func exposureOffset(step float32) float32 {
	return (1 - float32(int32(1/step))*step) / 2
}

// rayBlocked walks the blocks from one point to another and reports whether a collision
// box is in the way. Blocks not loaded do not block.
func (s *Host) rayBlocked(r *world.Region, from, to mgl32.Vec3) bool {
	var pos, end, step [3]int
	var next, delta, a, d [3]float64
	for n := range 3 {
		a[n], d[n] = float64(from[n]), float64(to[n]-from[n])
		pos[n], end[n] = itemFloor(from[n]), itemFloor(to[n])
		switch {
		case d[n] > 0:
			step[n], delta[n], next[n] = 1, 1/d[n], (float64(pos[n]+1)-a[n])/d[n]
		case d[n] < 0:
			step[n], delta[n], next[n] = -1, -1/d[n], (float64(pos[n])-a[n])/d[n]
		default:
			next[n] = math.Inf(1)
		}
	}
	for range clipLimit {
		b, ok := r.Block(cube.Pos{pos[0], pos[1], pos[2]}, 0)
		if !ok {
			return false
		}
		for _, box := range s.shapes().At(r, cube.Pos{pos[0], pos[1], pos[2]}, b) {
			if segmentHits(a, d, pos, box) {
				return true
			}
		}
		if pos == end {
			return false
		}
		n := shape.NextAxis(next)
		if next[n] > 1 {
			return false
		}
		pos[n] += step[n]
		next[n] += delta[n]
	}
	return false
}

// segmentHits reports whether the segment a+t*d, t in 0..1, passes through a block's box.
func segmentHits(a, d [3]float64, pos [3]int, box registry.Box) bool {
	t0, t1 := 0.0, 1.0
	for n := range 3 {
		lo, hi := float64(pos[n])+float64(box[n]), float64(pos[n])+float64(box[n+3])
		if d[n] == 0 {
			if a[n] < lo || a[n] > hi {
				return false
			}
			continue
		}
		enter, leave := (lo-a[n])/d[n], (hi-a[n])/d[n]
		if enter > leave {
			enter, leave = leave, enter
		}
		t0, t1 = max(t0, enter), min(t1, leave)
		if t0 > t1 {
			return false
		}
	}
	return true
}

// BlastBox is the player's body, unless spectating. Runs: the player's region.
func (p *Player) BlastBox() (lo, hi mgl32.Vec3, ok bool) {
	mode := p.gameMode
	if mode == GameModeDefault {
		mode = p.s.level.GameMode
	}
	if p.entity == nil || p.dead() || mode == GameModeSpectator {
		return lo, hi, false
	}
	lo, hi = p.bodyBox()
	return lo, hi, true
}

// BlastHit hurts the player and knocks it back from the entity that exploded, as a hit does.
func (p *Player) BlastHit(damage float32, src DamageSource) {
	if p.s.game.sys.Hurt(p, damage, src) && src.Blast != nil && p.entity != nil && !p.dead() {
		p.projectileKnockback(p.entity.Position().Sub(src.Blast.center()), mgl32.Vec3{}, tunedPush(p), 0)
	}
}

// BlastPush adds to the player's speed, less what its knockback resistance takes.
func (p *Player) BlastPush(push mgl32.Vec3) {
	left, ok := p.knockbackLeft()
	if !ok {
		return
	}
	p.move.velocity = p.move.velocity.Add(push.Mul(left))
	p.send(&packet.SetActorMotion{EntityRuntimeID: p.runtimeID, Velocity: p.move.velocity, Tick: p.entity.Tick()})
	p.flush()
}

// BlastBox is the item's box.
func (i *ItemActor) BlastBox() (lo, hi mgl32.Vec3, ok bool) {
	if i.taken || i.entity == nil {
		return lo, hi, false
	}
	at := i.entity.Position()
	half := mgl32.Vec3{ItemHalfSize, ItemHalfSize, ItemHalfSize}
	return at.Sub(half), at.Add(half), true
}

// BlastHit takes from the item's health, and it is gone at none left. An item that is
// not explodable takes nothing.
func (i *ItemActor) BlastHit(damage float32, _ DamageSource) {
	if i.stack.Name == itemname.NetherStar {
		return
	}
	i.health -= int32(damage)
	if i.health <= 0 {
		i.taken = true
		i.spillStored(i.entity)
		i.entity.Remove()
	}
}

// BlastPush adds to the item's speed.
func (i *ItemActor) BlastPush(push mgl32.Vec3) {
	if i.taken {
		return
	}
	i.vel = i.vel.Add(push)
	pushed(i.entity, i.vel)
}

// BlastBox is the orb's box.
func (o *XPOrb) BlastBox() (lo, hi mgl32.Vec3, ok bool) {
	if o.taken || o.entity == nil {
		return lo, hi, false
	}
	lo, hi = orbBox(o.entity.Position())
	return lo, hi, true
}

// BlastHit takes from the orb's health, for what BDS's orbs take damage from: of
// explosions, only those an entity caused.
func (o *XPOrb) BlastHit(damage float32, src DamageSource) {
	if src.Cause != DamageEntityExplosion {
		return
	}
	o.health -= int32(damage)
	if o.health <= 0 {
		o.remove(o.entity)
	}
}

// BlastPush adds to the orb's speed.
func (o *XPOrb) BlastPush(push mgl32.Vec3) {
	if o.taken {
		return
	}
	o.body.vel = o.body.vel.Add(push)
	pushed(o.entity, o.body.vel)
}

// pushed tells those who see an entity its new speed.
func pushed(e *world.Entity, vel mgl32.Vec3) {
	e.Send(&packet.SetActorMotion{EntityRuntimeID: e.RuntimeID(), Velocity: vel, Tick: e.Tick()})
}
