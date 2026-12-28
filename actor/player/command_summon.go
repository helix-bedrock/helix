package player

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/projectile"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

const (
	// eventFromExplosion is the event of the TNT definition that gives it the short fuse of TNT set off
	// by another explosion.
	eventFromExplosion = "from_explosion"
	// eventPrime is the event of the TNT minecart definition that lights it.
	eventPrime = "minecraft:on_prime"
	// summonedExperience is what an experience orb made by /summon is worth, measured on BDS 1.26.70.
	summonedExperience = 1
	// summonedRocketLife is how many ticks a firework rocket nobody launched flies: one of /summon or a
	// spawner, which has no item to take its flight from. Measured on BDS 1.26.70, always the same.
	summonedRocketLife = 28
)

// CanSummon reports a type Summon makes: every mob, the boats and minecarts Helix has, and the projectiles
// and other actors whose definition is summonable (an arrow, not a wither skull; a leash knot, not a painting).
func (s *Host) CanSummon(typ string) bool {
	if s.isProjectile(typ) || summonActors[typ] != nil {
		t, ok := s.reg.EntityTypes.ByName(typ)
		return ok && t.Summonable
	}
	return isVehicle(typ) || s.CanSpawnMob(typ)
}

// Summon adds what /summon names to w at pos, with event run in place of minecraft:entity_spawned when
// it is not empty (a fang and a projectile have no events). Only a mob takes name. A projectile starts at rest. With the
// region that holds the chunk of pos as w, the entity is in the world once Summon has returned, as on
// BDS, unless a listener refused its MobSpawnEvent (SpawnCommand). With another region or a dimension it joins, and
// the event fires, at the start of the next tick of the region that holds the chunk. False for a type it cannot
// make, and for a mob refused on w's own region: by a listener or by the peaceful difficulty (Mob.leavesPeace).
// Runs: as w's Add does.
func (s *Host) Summon(w world.Place, typ string, pos mgl32.Vec3, yaw float32, event, name string) bool {
	if !s.CanSummon(typ) {
		return false
	}
	if _, ok := s.placeActor(w, typ, pos, yaw, event); ok {
		return true
	}
	o, ok := s.newMob(presentMob(typ), pos, yaw, summonMethod(event), event)
	if !ok {
		return false
	}
	at := world.BlockAt(pos)
	// What another region decides later is not known here: the answer is then that of a mob that joins.
	made := true
	w.RunAt(chunkPosOf(at[0], at[2]), func(r *world.Region) {
		if name != "" {
			o.m.Ready(r)
			o.m.SummonNamed(name)
		}
		if ok := o.spawn(r, SpawnCommand); r == w {
			made = ok
		}
	})
	return made
}

// The ways a player spawned a mob, as clients are told (tellSpawned). Measured on BDS 1.26.70.
const (
	spawnedByEgg     = 1
	spawnedByCommand = 2
)

// tellSpawned tells the player's client that the player spawned a mob of typ, and how.
func (p *Player) tellSpawned(typ string, how int32) {
	if t, ok := p.s.reg.EntityTypes.ByName(typ); ok {
		p.send(actorEventData(p.runtimeID, packet.ActorEventPlayerSpawnedMob, int32(uint8(t.RuntimeID))<<16|how))
		p.flush()
	}
}

// Summoned tells the player's client that a command of the player's made what typ names. Clients are only told of mobs.
func (p *Player) Summoned(typ string) {
	if p.entity != nil && !isVehicle(typ) && summonActors[typ] == nil && p.s.CanSpawnMob(typ) {
		p.tellSpawned(typ, spawnedByCommand)
	}
}

// placeActor adds an actor that is no mob to w at pos, as /summon and a spawner make it: a projectile at
// rest, a boat or minecart, or one of summonActors. The entity is nil when it is not known yet or its value went
// to others (an experience orb). False for any other type. Runs: as w's Add does.
func (s *Host) placeActor(w world.Place, typ string, pos mgl32.Vec3, yaw float32, event string) (*world.Entity, bool) {
	// First, for a fishing hook's definition is a projectile's too.
	if summon := summonActors[typ]; summon != nil {
		return summon(s, w, pos, yaw, event), true
	}
	if spec, ok := s.projectileSpec(typ, ""); ok {
		return s.SpawnProjectile(w, spec, pos, mgl32.Vec3{}, 0, nil).entity, true
	}
	if conf, placed, ok := s.summonedVehicle(typ, pos, yaw, event); ok {
		e := w.NewEntity(conf)
		placed(e)
		w.Add(e)
		return e, true
	}
	return nil, false
}

// summonActors makes what is an actor of its own and no mob: a leash knot, an evoker's fang, a painting, and lit TNT, an experience orb and
// an End crystal, which have a definition as mobs have. As mobs they did not do what theirs do, and a saved one came back as TNT that
// never explodes. Those whose definition is not summonable only come from a spawner set to them: what they lack
// (an angler, an item, a potion) ends them soon, as measured on BDS 1.26.70. Run: as w's Add does.
var summonActors = map[string]func(s *Host, w world.Place, pos mgl32.Vec3, yaw float32, event string) *world.Entity{
	nameEvokerFang: func(s *Host, w world.Place, pos mgl32.Vec3, _ float32, _ string) *world.Entity {
		return s.SpawnEvokerFang(w, pos, behavior.NoID, 0).entity
	},
	nameTNT: func(s *Host, w world.Place, pos mgl32.Vec3, _ float32, event string) *world.Entity {
		fuse := s.redstone.Get().TNT.Fuse
		if event == eventFromExplosion {
			fuse = s.blastFuse()
		}
		return s.SpawnTNT(w, pos, fuse, nil).entity
	},
	entityname.XpOrb: func(s *Host, w world.Place, pos mgl32.Vec3, _ float32, _ string) *world.Entity {
		at := world.BlockAt(pos)
		w.RunAt(chunkPosOf(at[0], at[2]), func(r *world.Region) { s.SpawnExperience(r, pos, summonedExperience) })
		return nil
	},
	entityname.Cushion: func(s *Host, w world.Place, pos mgl32.Vec3, yaw float32, _ string) *world.Entity {
		return s.SpawnCushion(w, pos, yaw, cushionSummoned).entity
	},
	entityname.EnderCrystal: func(s *Host, w world.Place, pos mgl32.Vec3, yaw float32, _ string) *world.Entity {
		return s.spawnEndCrystal(w, pos, world.Rotation{Yaw: yaw, HeadYaw: yaw}, nil).entity
	},
	leashKnotID: func(s *Host, w world.Place, pos mgl32.Vec3, _ float32, _ string) *world.Entity {
		return s.spawnKnot(w, pos).entity
	},
	entityname.LightningBolt: func(s *Host, w world.Place, pos mgl32.Vec3, _ float32, _ string) *world.Entity {
		return s.Strike(w, pos).entity
	},
	entityname.FireworksRocket: func(s *Host, w world.Place, pos mgl32.Vec3, _ float32, _ string) *world.Entity {
		f := &FireworkRocket{s: s, dir: mgl32.Vec3{0, projectile.RocketRise, 0}, lifetime: summonedRocketLife}
		f.launch(w, pos)
		return f.entity
	},
	entityname.AreaEffectCloud: func(s *Host, w world.Place, pos mgl32.Vec3, _ float32, _ string) *world.Entity {
		// Of no size, so gone with its second tick.
		return s.SpawnCloud(w, pos, 0, CloudSpec{}, nil).entity
	},
	entityname.FishingHook: func(s *Host, w world.Place, pos mgl32.Vec3, _ float32, _ string) *world.Entity {
		// Without an angler it goes in its first tick.
		h := &FishingHook{s: s, gravity: true}
		s.addHook(w, h, pos)
		return h.entity
	},
	entityname.EyeOfEnderSignal: func(s *Host, w world.Place, pos mgl32.Vec3, _ float32, _ string) *world.Entity {
		// Nobody aimed it: it makes for 0, 0, 0 and always shatters.
		y := &EnderEye{s: s}
		y.add(w, pos)
		return y.entity
	},
	itemname.Painting: func(s *Host, w world.Place, pos mgl32.Vec3, _ float32, _ string) *world.Entity {
		return s.addPainting(w, pos, 0, s.game.motives.Get().List[0]).entity
	},
	fallingBlockID: func(s *Host, w world.Place, pos mgl32.Vec3, _ float32, _ string) *world.Entity {
		// pos is where its feet go; one half in the ground is pushed out on BDS, up to where this puts it.
		return s.SpawnFallingBlock(w, pos.Add(mgl32.Vec3{0, fallingHalf, 0}), s.reg.Blocks.Air()).entity
	},
	itemEntityID: func(s *Host, w world.Place, pos mgl32.Vec3, _ float32, _ string) *world.Entity {
		// An item of nothing is gone before anyone sees it, so it does not join the world.
		return s.newItem(ItemStack{}, mgl32.Vec3{}, 0, 0).enter(w, pos, world.Rotation{})
	},
}

// blastFuse is the fuse of TNT set off by an explosion, a random one between the configured two.
func (s *Host) blastFuse() int32 {
	conf := &s.redstone.Get().TNT
	return conf.BlastFuseMin + rand.Int32N(conf.BlastFuseMax-conf.BlastFuseMin+1) //nolint:gosec // gameplay randomness
}
