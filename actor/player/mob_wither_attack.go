package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob/wither"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// How the wither fights: what its state (actor/mob/wither) says is due, done to the world.

// witherCanShoot reports that nothing keeps the wither's heads from shooting.
func (m *Mob) witherCanShoot() bool { return m.wither.CanShoot(m.m.WantsDash()) }

// witherAttack is the fighting part of the tick.
func (m *Mob) witherAttack(r *world.Region, target behavior.Actor) {
	w, b := m.wither, m.m.Body()
	hard := m.s.Difficulty() >= DifficultyNormal
	if (b.OnGround || m.m.InWater()) && w.Landing {
		m.witherBlast(r, m.witherHead(0))
		w.Lands()
		if m.s.Difficulty() != DifficultyEasy {
			for range wither.Skeletons {
				if o, ok := m.s.newMob(entityname.WitherSkeleton, mglVec(b.Pos), 0, definition.InitSpawned, ""); ok && o.spawnAllowed(r, SpawnSummoned) {
					o.add(r)
				}
			}
		}
	}
	if w.MiddleDue() && target != nil && m.witherCanShoot() {
		m.witherShoot(0, witherTargetPos(target), w.Volley())
	}
	tick := r.CurrentTick()
	for i := range w.Heads {
		if !w.SideDue(i, tick) || !m.witherCanShoot() {
			continue
		}
		if w.Looks(i, tick, int64(mobRand{}.IntN(wither.LookSpread)), hard) {
			rnd := func(n float32) float32 { return (mobRand{}.Float32()*2 - 1) * n }
			m.witherShoot(1, mglVec(b.Pos).Add(mgl32.Vec3{rnd(wither.StraySide), rnd(wither.StrayUp), rnd(wither.StraySide)}), true)
		}
		m.witherSideHead(r, i, tick, hard)
	}
	if w.Breaks() {
		m.witherBreak(r, wither.HurtBreak, true)
	}
	if w.Reaches() {
		if w.Aerial {
			m.m.AskDash(true)
		} else {
			w.WindUp()
			if target != nil {
				w.Aim(vec(witherTargetPos(target).Sub(mglVec(b.Pos))))
			}
		}
	}
	if w.Charging {
		m.witherBreak(r, wither.ChargeBreak, false)
		m.witherRam(r)
	}
	w.WoundUp(target != nil)
	if w.HealsAlone() && !m.witherPlayersNear(r, wither.Lonely) {
		m.m.SetHealth(m.m.HealthValue() + 1)
	}
}

// witherSideHead is a side head's turn: without a target it picks a player in range that
// the middle head is not after; with one it shoots at it (not on easy) as long as it is
// alive, in range and in sight.
func (m *Mob) witherSideHead(r *world.Region, i int, tick int64, hard bool) {
	w := m.wither
	if w.Heads[i] == behavior.NoID {
		var near []*Player
		pos := mglVec(m.m.Pos())
		for _, e := range r.AppendEntities(nil) {
			p, ok := e.Owner().(*Player)
			if !ok || p.entity == nil || p.dead() {
				continue
			}
			if wither.InSideRange(vec(p.feet().Sub(pos))) {
				near = append(near, p)
			}
		}
		for range min(len(near), 10) {
			p := near[mobRand{}.IntN(len(near))]
			if id := behavior.ID(p.entity.UniqueID()); !p.invulnerable() && id != m.m.Target() {
				w.Heads[i] = id
				break
			}
		}
		return
	}
	a := m.s.Actor(r, w.Heads[i])
	p, _ := m.s.entityByID(r, w.Heads[i]).(*Player)
	if a == nil || !a.Alive() || p != nil && p.invulnerable() || mglVec(a.Pos()).Sub(mglVec(m.m.Pos())).Len() > wither.Range || !m.m.CanSee(a) {
		w.Heads[i] = behavior.NoID
		return
	}
	if hard {
		m.witherShoot(i+1, witherTargetPos(a), false)
		w.Shoots(i, tick, int64(mobRand{}.IntN(wither.ShotSpread)))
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
	start, way, ok := wither.Shot(vec(from), vec(at))
	if !ok {
		return
	}
	m.witherSound(soundWitherShoot, mglVec(m.m.Pos()))
	skull := m.s.newProjectile(spec, mglVec(start), mglVec(way), spec.Power, nil)
	skull.shooter, skull.fromMob = m, true
	skull.launch(m.entity.Region())
}

// witherBreak breaks the blocks in the wither's box grown by grow, with their drops, when
// mob griefing is on. Some blocks never break, and obsidian only when it is set.
func (m *Mob) witherBreak(r *world.Region, grow int, obsidian bool) {
	if !m.s.MobGriefing() {
		return
	}
	lo, hi := wither.Cells(m.m.Box(), grow)
	blocks, air, broke := m.s.reg.Blocks, m.s.reg.Blocks.Air(), false
	for x := lo[0]; x <= hi[0]; x++ {
		for z := lo[2]; z <= hi[2]; z++ {
			for y := lo[1]; y <= hi[1]; y++ {
				at := cube.Pos{x, y, z}
				id, ok := r.Block(at, 0)
				if !ok || id == air || !wither.Breaks(blocks.Name(id), obsidian) {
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

// witherRam hurts every other mob and player in the charging wither's way.
func (m *Mob) witherRam(r *world.Region) {
	b := wither.RamBox(m.m.Box())
	for _, e := range r.AppendEntitiesIn(nil, b.Min.X, b.Min.Z, b.Max.X, b.Max.Z) {
		switch o := e.Owner().(type) {
		case *Mob:
			if o != m && o.entity != nil && !o.Dead() && o.stand == nil && wither.Rams(b, o.m.Pos()) {
				m.hitMob(r, o, wither.ChargeDamage, true)
			}
		case *Player:
			if o.entity != nil && !o.dead() && wither.Rams(b, vec(o.feet())) {
				m.hitPlayer(r, o, wither.ChargeDamage, true)
			}
		}
	}
}
