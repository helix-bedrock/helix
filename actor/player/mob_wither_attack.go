package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// How the wither shoots and breaks blocks.
const (
	// witherChargeDamage is what its charge deals, witherWindup the ticks before a charge.
	witherChargeDamage = 15
	witherWindup       = 20
	// witherLonely is how far players have to be for it to heal.
	witherLonely = 50
	// witherIdleShots is how many idle looks a side head takes before the blue skull.
	witherIdleShots = 15
	// soundWitherShoot is the sound of a shot skull, soundWitherBreak the one of blocks it breaks.
	soundWitherShoot = "shoot"
	soundWitherBreak = "break.block"
)

// canShoot reports that nothing keeps the wither's heads from shooting.
func (m *Mob) witherCanShoot() bool {
	w := m.wither
	return w.reach == 0 && !m.m.WantsDash() && !w.charging && w.windup == 0 && w.cooldown <= 0
}

// witherAttack is the fighting part of the tick.
func (m *Mob) witherAttack(r *world.Region, target behavior.Actor) {
	w, b := m.wither, m.m.Body()
	hard := m.s.Difficulty() >= 2
	if (b.OnGround || m.m.InWater()) && w.landing {
		m.witherBlast(r, m.witherHead(0))
		w.landing, w.stun = false, witherStun
		if m.s.Difficulty() != 1 {
			for range 3 {
				if o, ok := m.s.newMob(entityname.WitherSkeleton, mglVec(b.Pos), 0, definition.InitSpawned, ""); ok && o.spawnAllowed(r, SpawnSummoned) {
					o.add(r)
				}
			}
		}
	}
	if w.shot--; w.shot <= 0 {
		if target != nil && m.witherCanShoot() {
			m.witherShoot(0, witherTargetPos(target), w.nextVolleyShot())
		}
		w.shot = w.interval
	}
	tick := r.CurrentTick()
	for i := range w.heads {
		if tick < w.next[i] || !m.witherCanShoot() {
			continue
		}
		w.next[i] = tick + 10 + int64(mobRand{}.IntN(10))
		if hard {
			if w.idle[i]++; w.idle[i] > witherIdleShots+1 {
				w.idle[i] = 0
				if i == 0 {
					rnd := func(n float32) float32 { return (mobRand{}.Float32()*2 - 1) * n }
					m.witherShoot(1, mglVec(b.Pos).Add(mgl32.Vec3{rnd(10), rnd(5), rnd(10)}), true)
				}
			}
		}
		m.witherSideHead(r, i, tick, hard)
	}
	if w.breaking > 0 {
		if w.breaking--; w.breaking == 0 {
			m.witherBreak(r, 1, true)
		}
	}
	if w.reach > 0 {
		if w.reach--; w.reach == 0 {
			switch {
			case w.aerial:
				m.m.AskDash(true)
			default:
				w.windup = witherWindup
				if target != nil {
					if d := witherTargetPos(target).Sub(mglVec(b.Pos)); d.Len() > 1e-4 {
						w.dir = d.Normalize()
					}
				}
			}
		}
	}
	if w.charging {
		m.witherBreak(r, 2, false)
		m.witherRam(r)
	}
	if w.windup > 0 {
		if w.windup--; w.windup == 0 && target != nil {
			w.charge, w.charging = witherChargeTicks, true
		}
	}
	if w.age%20 == 0 && !m.witherPlayersNear(r, witherLonely) {
		m.m.SetHealth(m.m.HealthValue() + 1)
	}
}

// nextVolleyShot advances the middle head after it has acquired a shot. BDS
// 1.26.70 ends each four-shot volley with a blue skull and schedules its maneuver.
func (w *witherBoss) nextVolleyShot() bool {
	w.volleyShots++
	if w.volleyShots < 4 {
		return false
	}
	w.volleyShots = 0
	w.reach = 40
	if !w.aerial {
		w.alternateVolley = !w.alternateVolley
		if !w.alternateVolley {
			w.reach = 0
			w.cooldown = 60
		}
	}
	return true
}

// witherSideHead is a side head's turn: without a target it picks a player in range that
// the middle head is not after; with one it shoots at it (not on easy) as long as it is
// alive, in range and in sight.
func (m *Mob) witherSideHead(r *world.Region, i int, tick int64, hard bool) {
	w := m.wither
	if w.heads[i] == behavior.NoID {
		var near []*Player
		pos := mglVec(m.m.Pos())
		for _, e := range r.AppendEntities(nil) {
			p, ok := e.Owner().(*Player)
			if !ok || p.entity == nil || p.dead() {
				continue
			}
			d := p.feet().Sub(pos)
			if abs32(d[0]) <= witherRange && abs32(d[2]) <= witherRange && abs32(d[1]) <= witherRangeY {
				near = append(near, p)
			}
		}
		for range min(len(near), 10) {
			p := near[mobRand{}.IntN(len(near))]
			if id := behavior.ID(p.entity.UniqueID()); !p.invulnerable() && id != m.m.Target() {
				w.heads[i] = id
				break
			}
		}
		return
	}
	a := m.s.Actor(r, w.heads[i])
	p, _ := m.s.entityByID(r, w.heads[i]).(*Player)
	if a == nil || !a.Alive() || p != nil && p.invulnerable() || mglVec(a.Pos()).Sub(mglVec(m.m.Pos())).Len() > witherRange || !m.m.CanSee(a) {
		w.heads[i] = behavior.NoID
		return
	}
	if hard {
		m.witherShoot(i+1, witherTargetPos(a), false)
		w.next[i] = tick + 40 + int64(mobRand{}.IntN(20))
		w.idle[i] = 0
	}
}

// witherShoot fires a skull from a head at a point; the blue one flies slower and breaks
// more.
func (m *Mob) witherShoot(head int, at mgl32.Vec3, blue bool) {
	def := entityname.WitherSkull
	if blue {
		def = entityname.WitherSkullDangerous
	}
	spec, ok := m.s.ProjectileSpec(def)
	if !ok {
		return
	}
	from := m.witherHead(head)
	from[1] = m.m.Eyes().Y + spec.Offset[1]
	at[1] -= 0.5
	dir := at.Sub(from)
	flat := float32(math.Hypot(float64(dir[0]), float64(dir[2])))
	if flat < 1e-7 {
		return
	}
	from[0] += dir[0] / flat
	from[2] += dir[2] / flat
	m.witherSound(soundWitherShoot, mglVec(m.m.Pos()))
	skull := m.s.newProjectile(spec, from, dir, spec.Power, nil)
	skull.shooter, skull.fromMob = m, true
	skull.launch(m.entity.Region())
}

// witherBreak breaks the blocks in the wither's box grown by grow, with their drops, when
// mob griefing is on. Some blocks never break, and obsidian only when it is set.
func (m *Mob) witherBreak(r *world.Region, grow int, obsidian bool) {
	if !m.s.MobGriefing() {
		return
	}
	b := m.m.Box()
	// BDS takes the box's cells rounded toward zero, not down.
	fl := func(f float32) int { return int(f) }
	blocks, air, broke := m.s.reg.Blocks, m.s.reg.Blocks.Air(), false
	for x := fl(b.Min.X) - grow; x <= fl(b.Max.X)+grow; x++ {
		for z := fl(b.Min.Z) - grow; z <= fl(b.Max.Z)+grow; z++ {
			for y := fl(b.Min.Y) - grow; y <= fl(b.Max.Y)+grow; y++ {
				at := cube.Pos{x, y, z}
				id, ok := r.Block(at, 0)
				if !ok || id == air || !witherBreaks(blocks.Name(id), obsidian) {
					continue
				}
				m.s.MobDestroyBlock(r, behavior.Pos{X: int32(x), Y: int32(y), Z: int32(z)}, m.m)
				broke = true
			}
		}
	}
	if broke {
		m.witherSound(soundWitherBreak, m.witherCentre())
	}
}

// witherProof are the blocks a wither never breaks, BDS's fixed list. Liquids are not on it:
// its break removes water and lava like any block.
var witherProof = map[string]struct{}{
	blockname.Bedrock: {}, blockname.EndPortal: {}, blockname.EndPortalFrame: {},
	blockname.CommandBlock: {}, blockname.RepeatingCommandBlock: {}, blockname.ChainCommandBlock: {},
	blockname.Barrier: {}, blockname.InvisibleBedrock: {}, blockname.BorderBlock: {},
	blockname.Allow: {}, blockname.Deny: {}, blockname.Chalkboard: {}, blockname.Camera: {},
	blockname.StructureBlock: {}, blockname.StructureVoid: {}, blockname.ReinforcedDeepslate: {},
}

// witherSpares reports a block a wither skull's blast never breaks: the same list, with
// obsidian allowed.
func witherSpares(name string) bool {
	_, ok := witherProof[name]
	return ok
}

// witherBreaks reports whether a wither breaks the block; obsidian only when it is set.
func witherBreaks(name string, obsidian bool) bool {
	if _, ok := witherProof[name]; ok {
		return false
	}
	return obsidian || name != blockname.Obsidian
}

// witherRam hurts every other mob and player in the charging wither's way.
func (m *Mob) witherRam(r *world.Region) {
	b := m.m.Box()
	lo := mgl32.Vec3{b.Min.X - 1, b.Min.Y - 4, b.Min.Z - 1}
	hi := mgl32.Vec3{b.Max.X + 1, b.Max.Y + 4, b.Max.Z + 1}
	in := func(p mgl32.Vec3) bool {
		return p[0] >= lo[0] && p[0] <= hi[0] && p[1] >= lo[1]-2 && p[1] <= hi[1] && p[2] >= lo[2] && p[2] <= hi[2]
	}
	for _, e := range r.AppendEntitiesIn(nil, lo[0], lo[2], hi[0], hi[2]) {
		switch o := e.Owner().(type) {
		case *Mob:
			if o != m && o.entity != nil && !o.Dead() && o.stand == nil && in(mglVec(o.m.Pos())) {
				m.hitMob(r, o, witherChargeDamage, true)
			}
		case *Player:
			if o.entity != nil && !o.dead() && in(o.feet()) {
				m.hitPlayer(r, o, witherChargeDamage, true)
			}
		}
	}
}
