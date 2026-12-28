package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/mob/dragon"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// The ender dragon's side of the engine: the end crystals it heals from and the
// breath it leaves where it breathes fire (mob.DragonHooks), its death and its boss bar.

// dragonBreath is the cloud the dragon's flame leaves, as the dragon fireball's
// spawn_aoe_cloud in the definition: harming (potion 23), the dragonbreath particle, a
// player touched again every 20 ticks, never its owner.
const (
	dragonBreathPotion  = 23
	dragonBreathReapply = 20
	dragonBreathName    = "dragonbreath"
)

var _ mob.DragonHooks = (*Mob)(nil)

// EndCrystals implements mob.DragonHooks: the live end crystals whose boxes touch b. It only
// reads, so it is safe while mobs think.
func (m *Mob) EndCrystals(r *world.Region, dst []mob.Crystal, b behavior.Box) []mob.Crystal {
	sc := m.s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, b.Min.X-crystalSize, b.Min.Z-crystalSize, b.Max.X+crystalSize, b.Max.Z+crystalSize)
	for _, e := range sc.list {
		c, ok := e.Owner().(*EndCrystal)
		if !ok || c.gone {
			continue
		}
		p := e.Position()
		h := float32(crystalSize) / 2
		if p[0]+h <= b.Min.X || p[0]-h >= b.Max.X || p[1]+crystalSize <= b.Min.Y || p[1] >= b.Max.Y ||
			p[2]+h <= b.Min.Z || p[2]-h >= b.Max.Z {
			continue
		}
		dst = append(dst, mob.Crystal{ID: behavior.ID(e.UniqueID()), Pos: vec(p)})
	}
	return dst
}

// SpawnDragonBreath implements mob.DragonHooks: the breath cloud, radius wide for duration
// ticks.
func (m *Mob) SpawnDragonBreath(_ *mob.Mob, p behavior.Vec3, radius float32, duration int32) {
	r := m.entity.Region()
	if r == nil || m.gone {
		return
	}
	spec := CloudSpec{Duration: duration, Radius: radius, ReapplicationDelay: dragonBreathReapply,
		Particle: projectile.CloudParticle(dragonBreathName)}
	m.s.SpawnCloud(r, mgl32.Vec3{p.X, p.Y, p.Z}, dragonBreathPotion, spec, nil)
}

// dragonDeathTick drops the dying ender dragon's experience in bursts where it died, as BDS
// does. Runs: the mob's region.
func (m *Mob) dragonDeathTick(e *world.Entity) {
	// A dead mob's moves are otherwise not applied: its last flight step still counts.
	b := m.m.Body()
	pitch, yaw, head, _ := m.m.Rotation()
	e.Apply(world.Movement{Pos: mglVec(b.Pos), Rot: world.Rotation{Pitch: pitch, Yaw: yaw, HeadYaw: head}, Tick: e.Tick()})
	t := m.m.DeathTime()
	if t == 1 {
		// No move follows, so players far off, who get only some of them, get this one.
		m.moves.sendNow(e)
	}
	if !dragon.BurstDue(t) || m.s.dragonXP == nil || !m.s.mobLoot() || m.sculkTaken {
		return
	}
	if r := e.Region(); r != nil {
		m.s.SpawnExperience(r, e.Position(), dragon.Burst(m.s.dragonXP(e.UniqueID())))
	}
}

// DragonLostCrystal tells the ender dragon id that by broke the crystal c, nil for no player: the one
// nearest the crystal is then blamed. Runs: owner of r.
func (s *Host) DragonLostCrystal(r *world.Region, id int64, c FoundCrystal, by *Player) {
	if by == nil {
		by, _, _ = s.nearestPlayer(r, c.Pos, dragon.BlameReach)
	}
	e := s.liveEntity(id)
	if e == nil {
		return
	}
	e.Do(func(_ *world.Region, e *world.Entity) {
		m, ok := e.Owner().(*Mob)
		if !ok || !m.isDragon() || m.Dead() {
			return
		}
		blamed := behavior.NoID
		if by != nil {
			blamed = behavior.ID(by.entity.UniqueID())
		}
		m.m.DragonLostCrystal(behavior.ID(c.ID), blamed, func() { m.hurt(dragon.CrystalHit, by, DamageBlockExplosion) })
	})
}

// tickDragonBar keeps the ender dragon's boss bar: its health, which
// stays at 1 while a killed dragon flies to the podium.
func (m *Mob) tickDragonBar(r *world.Region) {
	if !m.isDragon() || m.entity == nil || r == nil || m.gone {
		return
	}
	if m.dragonBar == nil {
		m.dragonBar = &mobBossBar{}
	}
	b := m.dragonBar
	b.age++
	m.bossBarTick(r, b, b.age, dragonBarRange, packet.BossEventColourPurple, m.m.HealthValue())
}

// dragonGone takes the dragon's bar from everyone as it leaves.
func (m *Mob) dragonGone() {
	if m.dragonBar != nil {
		m.bossBarGone(m.dragonBar)
	}
}

// partHit is the first of the dragon's parts, each grown by grow, that a flight from from to to
// enters, and how far along it. Projectiles fly through the rest of its box.
func (m *Mob) partHit(from, to, grow mgl32.Vec3) (part dragon.Part, at float64, hits bool) {
	var parts [mob.DragonParts]behavior.Box
	if !m.m.DragonPartBoxes(&parts) {
		return part, 0, false
	}
	return dragon.FirstPart(&parts, func(b behavior.Box) (float64, bool) {
		return shape.Enters(from, to, mglVec(b.Min).Sub(grow), mglVec(b.Max).Add(grow))
	})
}

// hitDragon is hitMob for an ender dragon, by the part hit. While it sits a projectile does it no
// harm and catches fire.
func (t *Projectile) hitDragon(hit projectileHit) {
	if hit.mob.m.Flag(behavior.FlagSitting) && t.impactDamage() > 0 {
		t.fireTicks = projectileFireSeconds * ticksPerSec
	}
	hit.mob.m.DragonStruck(hit.part, func() { t.hitMob(hit.mob, hit.pos) })
}
