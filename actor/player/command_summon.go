package player

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
)

const (
	// eventFromExplosion is the event of the TNT definition that gives it the short fuse of TNT set off
	// by another explosion.
	eventFromExplosion = "from_explosion"
	// summonedExperience is what an experience orb made by /summon is worth, measured on BDS 1.26.70.
	summonedExperience = 1
)

// CanSummon reports a type Summon makes: every mob, the evoker's fang, the leash knot, boats and minecarts
// Helix has, and the projectiles whose definition is summonable (an arrow, not a wither skull).
func (s *Host) CanSummon(typ string) bool {
	if s.isProjectile(typ) {
		t, ok := s.reg.EntityTypes.ByName(typ)
		return ok && t.Summonable
	}
	return typ == nameEvokerFang || isVehicle(typ) || summonActors[typ] != nil || s.CanSpawnMob(typ)
}

// Summon adds what /summon names to w at pos, with event run in place of minecraft:entity_spawned when
// it is not empty (a fang and a projectile have no events). Only a mob takes name. A projectile starts at rest. With the
// region that holds the chunk of pos as w, the entity is in the world once Summon has returned, as on
// BDS, unless a listener refused its MobSpawnEvent (SpawnCommand). With another region or a dimension it joins, and
// the event fires, at the start of the next tick of the region that holds the chunk. False for a type it cannot
// make. Runs: as w's Add does.
func (s *Host) Summon(w world.Place, typ string, pos mgl32.Vec3, yaw float32, event, name string) bool {
	if typ == nameEvokerFang {
		s.SpawnEvokerFang(w, pos, behavior.NoID, 0)
		return true
	}
	if spec, ok := s.projectileSpec(typ, ""); ok {
		if !s.CanSummon(typ) {
			return false
		}
		s.SpawnProjectile(w, spec, pos, mgl32.Vec3{}, 0, nil)
		return true
	}
	if conf, placed, ok := s.summonedVehicle(typ, pos, yaw, event); ok {
		e := w.NewEntity(conf)
		placed(e)
		w.Add(e)
		return true
	}
	if summon := summonActors[typ]; summon != nil {
		summon(s, w, pos, yaw, event)
		return true
	}
	o, ok := s.newMob(typ, pos, yaw, summonMethod(event), event)
	if !ok {
		return false
	}
	if name != "" {
		o.m.SetNameTag(name)
	}
	at := world.BlockAt(pos)
	w.RunAt(chunkPosOf(at[0], at[2]), func(r *world.Region) { o.spawn(r, SpawnCommand) })
	return true
}

// summonActors makes what is an actor of its own and no mob: a leash knot, and lit TNT, an experience orb and
// an End crystal, which have a definition as mobs have. As mobs they did not do what theirs do, and a saved one came back as TNT that
// never explodes. Run: anywhere.
var summonActors = map[string]func(s *Host, w world.Place, pos mgl32.Vec3, yaw float32, event string){
	nameTNT: func(s *Host, w world.Place, pos mgl32.Vec3, _ float32, event string) {
		fuse := s.redstone.Get().TNT.Fuse
		if event == eventFromExplosion {
			fuse = s.blastFuse()
		}
		s.SpawnTNT(w, pos, fuse, nil)
	},
	entityname.XpOrb: func(s *Host, w world.Place, pos mgl32.Vec3, _ float32, _ string) {
		at := world.BlockAt(pos)
		w.RunAt(chunkPosOf(at[0], at[2]), func(r *world.Region) { s.SpawnExperience(r, pos, summonedExperience) })
	},
	entityname.EnderCrystal: func(s *Host, w world.Place, pos mgl32.Vec3, yaw float32, _ string) {
		s.spawnEndCrystal(w, pos, world.Rotation{Yaw: yaw, HeadYaw: yaw}, nil)
	},
	leashKnotID: func(s *Host, w world.Place, pos mgl32.Vec3, _ float32, _ string) { s.spawnKnot(w, pos) },
}

// blastFuse is the fuse of TNT set off by an explosion, a random one between the configured two.
func (s *Host) blastFuse() int32 {
	conf := &s.redstone.Get().TNT
	return conf.BlastFuseMin + rand.Int32N(conf.BlastFuseMax-conf.BlastFuseMin+1) //nolint:gosec // gameplay randomness
}
