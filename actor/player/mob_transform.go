package player

import (
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
)

// Transform turns the mob into another one when its minecraft:transformation comes due:
// as BDS 1.26.60's transformation does it, in BDS's order:
//
//   - drop_equipment throws out everything the mob holds and wears (Mob);
//     drop_inventory has nothing to drop, mobs have no inventory yet;
//
//   - the new entity is made where the old one stands, with its rotation, init method
//     transformed (or the event of an "id<event>" into), its name tag copied, and the old one
//     removed without dying;
//
//   - preserve_equipment puts both hands and the five armour slots on the new mob where the
//     old one had an item;
//
//   - a persistent mob stays persistent; each transformation_sound plays at the old mob's
//     body (a name that is not a level sound event, such as the pig's "mob.pig.death",
//     plays nothing); a leashed mob's leash moves to the new one;
//
//   - add's component groups go on the new mob.
//
//   - the trade level (keep_level), the offers and the cured discounts go on (mob_cure.go).
//
// Not done: keep_owner (mobs have no owners yet); health is not carried (BDS does not
// either). With preserve_equipment the new mob does not roll its own equipment table.
func (m *Mob) Transform(_ *mob.Mob, c state.TransformationConfig) {
	r := m.entity.Region()
	if r == nil || m.gone || c.Into == "" {
		return
	}
	at := m.entity.Position()
	pitch, yaw, _, _ := m.m.Rotation()
	into, event := splitSpawnEvent(c.Into)
	if to, ok := legacyEntityName(into); ok {
		into = to
	}
	method := definition.InitTransformed
	if event != "" {
		method = definition.InitEvent
	}
	n, ok := m.s.newMob(into, at, yaw, method, event)
	if !ok || !n.spawnAllowed(r, SpawnTransformed) {
		return
	}
	if c.DropEquipment {
		m.dropAllEquipment(at)
	}
	n.m.SetRotation(yaw, pitch)
	n.m.SetInitOther(m.m.Snapshot())
	if name := m.m.NameTag(); name != "" {
		n.m.SetNameTag(name)
		n.m.SetNameVisible(m.m.Flag(mob.FlagAlwaysShowName))
	}
	if c.PreserveEquipment {
		m.passEquipment(n)
	}
	if m.m.Persistent() {
		n.m.SetPersistent()
	}
	if h := m.m.LeashHolder(); h != behavior.NoID {
		n.m.SetLeashHolder(h)
	}
	for _, g := range c.Add {
		n.m.AddGroup(g)
	}
	m.passTrades(n, c)
	body := mglVec(m.m.BodyCentre())
	for _, s := range c.TransformationSound {
		if !mob.SoundKnown(s) {
			continue
		}
		playSound(r, world.BlockAt(body), soundEvent{name: s, pos: body, extra: -1, entity: m.m.Type(), baby: m.m.Baby()}, nil)
	}
	n.add(r)
	m.s.entityRemoved(m.entity, RemoveTransformed)
	m.remove(m.entity)
}

// PlainSound plays a sound that names no mob to those who see this one.
func (m *Mob) PlainSound(_ *mob.Mob, name string, at behavior.Vec3) {
	if m.entity != nil && m.entity.Region() != nil {
		m.entity.Send(soundEvent{name: name, pos: mglVec(at), extra: -1}.packet())
	}
}

// splitSpawnEvent splits "minecraft:drowned<minecraft:as_adult>" into the identifier and the
// event; the event is "" when there is none.
func splitSpawnEvent(id string) (typ, event string) {
	if i := strings.IndexByte(id, '<'); i > 0 && strings.HasSuffix(id, ">") {
		return id[:i], id[i+1 : len(id)-1]
	}
	return id, ""
}

// pigZombieID is the zombified piglin's old name.
const pigZombieID = "minecraft:pig_zombie"

// legacyEntityName is the entity an old identifier names: vanilla's pig still turns into
// "minecraft:pig_zombie", the zombified piglin's old name (BDS 1.26.60 keeps the string
// beside "zombie_pigman"; its alias table was not traced).
func legacyEntityName(id string) (string, bool) {
	if id == pigZombieID {
		return entityname.ZombiePigman, true
	}
	return "", false
}

// dropAllEquipment throws out every item the mob holds and wears, whatever its drop chances.
func (m *Mob) dropAllEquipment(at mgl32.Vec3) {
	r := m.entity.Region()
	for slot := range m.items.stacks {
		it := m.items.stacks[slot]
		if it.Empty() {
			continue
		}
		m.items.stacks[slot] = ItemStack{}
		m.m.SetEquipment(slot, behavior.Item{})
		m.s.spawnMobDrop(r, it, at)
	}
}

// passEquipment puts the mob's held and worn items on n, slot for slot, where it has one.
// The new mob then does not roll its own equipment table.
func (m *Mob) passEquipment(n *Mob) {
	n.needEquip = false
	for slot, it := range m.items.stacks {
		if !it.Empty() {
			n.setItem(slot, it)
			n.playEquipSound(m.entity.Region(), slot, ItemStack{})
			n.items.drop[slot] = m.items.drop[slot]
			n.items.picked[slot] = m.items.picked[slot]
		}
	}
}

// Debug helpers that change the mobs near a player (/debug group, the transform test). Runs:
// any goroutine; the work runs on the player's region and the count comes later through done.

// AddMobGroupNear adds the component group to every mob within radius blocks (flat) of p, as
// an event's add does, for /debug group: a zombie with minecraft:can_break_doors, which BDS
// gives only one spawn in ten. It reports false when p's region could not be reached.
func (s *Host) AddMobGroupNear(p *Player, group string, radius float32, done func(n int)) bool {
	return mobsNear(p, radius, func(m *Mob) bool {
		m.m.AddGroup(group)
		return true
	}, done)
}

// SetTransformTimerNear sets the ticks left of every transforming mob within radius blocks
// (flat) of p, such as a zombie villager being cured. It reports false when p's region could
// not be reached; done gets the number of mobs changed.
func (s *Host) SetTransformTimerNear(p *Player, ticks int32, radius float32, done func(n int)) bool {
	return mobsNear(p, radius, func(m *Mob) bool { return m.m.SetTransformTimer(ticks) }, done)
}

// mobsNear runs fn on every living mob within radius blocks (flat) of p and gives done the
// number fn returned true for.
func mobsNear(p *Player, radius float32, fn func(*Mob) bool, done func(n int)) bool {
	return p.Run(func(p *Player) {
		r := p.entity.Region()
		if r == nil {
			done(0)
			return
		}
		at := p.entity.Position()
		n := 0
		for _, e := range r.AppendEntitiesIn(nil, at[0]-radius, at[2]-radius, at[0]+radius, at[2]+radius) {
			m, ok := e.Owner().(*Mob)
			if !ok || m.Dead() {
				continue
			}
			pos := e.Position()
			dx, dz := pos[0]-at[0], pos[2]-at[2]
			if dx*dx+dz*dz > radius*radius {
				continue
			}
			if fn(m) {
				n++
			}
		}
		done(n)
	})
}
