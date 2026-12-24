package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
)

// MobHurtEvent fires when a mob is about to be hurt, once its damage sensors and its hurt time
// let the hurt through, before its armour takes its share. Cancelled, it is not hurt and its
// hurt time does not start; Damage may be changed (in its hurt time a mob takes only what goes
// past the hurt before). A dead mob and an armour stand fire none. Runs: the mob's region.
type MobHurtEvent struct {
	Cancellable
	Mob *Mob
	// Region is the mob's region and Pos where its feet are.
	Region *world.Region
	Pos    mgl32.Vec3
	Damage float32
	Cause  DamageCause
	// ByPlayer is the player that hurt it and ByMob the mob, nil for none.
	ByPlayer *Player
	ByMob    *Mob
}

// OnMobHurt listens to mobs being hurt.
func OnMobHurt(s *Setup, fn func(e *MobHurtEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.mobHurtEv, fn, p, opts...)
}

// Hurting is the mob.HurtingHooks hook: the MobHurtEvent.
func (m *Mob) Hurting(_ *mob.Mob, amount float32, cause int, by behavior.ID) (float32, bool) {
	if m.entity != nil && !m.witherHurting(DamageCause(cause), by) {
		return 0, false
	}
	ev := &m.s.game.mobHurtEv
	if !ev.Has() || m.entity == nil {
		return amount, true
	}
	r := m.entity.Region()
	e := MobHurtEvent{Mob: m, Region: r, Pos: mglVec(m.m.Pos()), Damage: amount, Cause: DamageCause(cause)}
	if r != nil {
		switch o := m.s.entityByID(r, by).(type) {
		case *Player:
			e.ByPlayer = o
		case *Mob:
			e.ByMob = o
		}
	}
	ev.fire(&e)
	if e.Cancelled() || m.gone {
		return 0, false
	}
	return e.Damage, true
}

var _ mob.HurtingHooks = (*Mob)(nil)

// MobDeathEvent fires when a mob dies of a hurt, before it drops anything. Drops may be changed:
// each falls where it would have, one added where the mob died. Experience, what it leaves
// once its death has run its course (none while the mob loot rule is off), may be changed too:
// what the event leaves drops whatever the rule says, as the drops do. Runs: the mob's region.
type MobDeathEvent struct {
	Mob *Mob
	// Region is the mob's region and Pos where its feet are.
	Region *world.Region
	Pos    mgl32.Vec3
	Cause  DamageCause
	// Killer is the player that killed it, nil for none.
	Killer     *Player
	Drops      []ItemStack
	Experience int32
}

// OnMobDeath listens to mobs dying.
func OnMobDeath(s *Setup, fn func(e *MobDeathEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.mobDeathEv, fn, p, opts...)
}

// deathDrop is an item a dying mob drops, and where.
type deathDrop struct {
	item ItemStack
	at   mgl32.Vec3
}

// deathItem drops it at at for the mob's death, or keeps it for the MobDeathEvent.
func (m *Mob) deathItem(r *world.Region, it ItemStack, at mgl32.Vec3) {
	if m.deathDrops != nil {
		*m.deathDrops = append(*m.deathDrops, deathDrop{it, at})
		return
	}
	m.s.spawnMobDrop(r, it, at)
}

// dropsOfDeath drops what the mob leaves when it dies, as BDS 1.26.60's death: its inventory
// first, then its equipment and loot, and a struck turtle's bowl whatever the mob loot rule
// says. With MobDeathEvent listeners, what they leave of it.
func (m *Mob) dropsOfDeath(r *world.Region, cause DamageCause) {
	ev := &m.s.game.mobDeathEv
	if !ev.Has() {
		m.deathItems(r, cause)
		return
	}
	var drops []deathDrop
	m.deathDrops = &drops
	m.deathItems(r, cause)
	m.deathDrops = nil
	e := MobDeathEvent{Mob: m, Region: r, Pos: mglVec(m.m.Pos()), Cause: cause, Killer: m.killer(), Drops: make([]ItemStack, len(drops))}
	if m.s.mobLoot() {
		e.Experience = m.m.DeathExperience()
	}
	for i, d := range drops {
		e.Drops[i] = d.item
	}
	ev.fire(&e)
	for i, it := range e.Drops {
		if it.Empty() {
			continue
		}
		at := m.entity.Position()
		if i < len(drops) {
			at = drops[i].at
		}
		m.s.spawnMobDrop(r, it, at)
	}
	m.deathXP, m.deathXPSet = max(e.Experience, 0), true
}

// deathItems drops the mob's inventory, equipment, loot and a struck turtle's bowl.
func (m *Mob) deathItems(r *world.Region, cause DamageCause) {
	m.dropInventoryOnDeath(r)
	m.dropOnDeath(r)
	if cause == DamageLightning && m.m.Type() == entityname.Turtle {
		m.deathItem(r, ItemStack{Name: itemname.Bowl, Count: 1}, m.entity.Position())
	}
}

// TameEvent is a player about to tame Mob: the roll with the item it fed took. Cancel it and
// the try fails as a lost roll does, the item still used. Runs: the player's region.
type TameEvent struct {
	Cancellable
	Player *Player
	Mob    *Mob
}

// OnTame listens to players taming mobs.
func OnTame(s *Setup, fn func(e *TameEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.tameEv, fn, p, opts...)
}

// BreedEvent is Mob and Partner about to have Baby, made but not yet in the world; Breeder
// is the player who fed them, nil for none or one not in the region. Cancel it and no baby
// comes: the parents still leave love. Runs: the mob's region.
type BreedEvent struct {
	Cancellable
	Region  *world.Region
	Pos     mgl32.Vec3
	Mob     *Mob
	Partner *Mob
	Baby    *Mob
	Breeder *Player
}

// OnBreed listens to mobs having babies by breeding.
func OnBreed(s *Setup, fn func(e *BreedEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.breedEv, fn, p, opts...)
}

// MayTame implements mob.TameHooks: the TameEvent of the player taming the mob.
func (m *Mob) MayTame(_ *mob.Mob, player behavior.Actor) bool {
	ev := &m.s.game.tameEv
	if !ev.Has() {
		return true
	}
	r := m.entity.Region()
	if r == nil {
		return true
	}
	p := m.s.ownerPlayer(r, player.ID())
	if p == nil {
		return true
	}
	e := TameEvent{Player: p, Mob: m}
	ev.fire(&e)
	return !e.Cancelled()
}

// breedAllowed fires the BreedEvent of m having baby with the partner and love cause of b:
// false if a listener refused it.
func (m *Mob) breedAllowed(r *world.Region, baby *Mob, partner, cause behavior.ID) bool {
	ev := &m.s.game.breedEv
	if !ev.Has() {
		return true
	}
	e := BreedEvent{Region: r, Pos: m.entity.Position(), Mob: m, Baby: baby, Breeder: m.s.ownerPlayer(r, cause)}
	if o, ok := m.s.entityByID(r, partner).(*Mob); ok {
		e.Partner = o
	}
	ev.fire(&e)
	return !e.Cancelled()
}
