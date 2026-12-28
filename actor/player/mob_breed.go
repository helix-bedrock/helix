package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Breeding, feeding and leashes on the engine side: the mob package decides (breed.go),
// this makes the babies, drops the experience and the leads, and runs a player's feed and
// lead clicks. Leash knots on fences are in entity_leashknot.go.

// flagTamed is BDS's tamed actor flag, which a born baby takes from a tame parent.
const flagTamed = 28

// Born makes a baby beside its parent with minecraft:entity_born, persistent as
// createBornActor makes every baby, in the middle of the parent's block, and tame with the parent's owner when the birth says so.
func (m *Mob) Born(_ *mob.Mob, b state.Birth) behavior.Actor {
	r := m.entity.Region()
	if r == nil || b.Baby == "" {
		return nil
	}
	_, yaw, _, _ := m.m.Rotation()
	baby, ok := m.s.newMob(b.Baby, m.birthPlace(), yaw, definition.InitBorn, "")
	if !ok {
		return nil
	}
	baby.m.SetPersistent()
	if b.Tame {
		baby.m.SetFlag(flagTamed, true)
		baby.m.SetOwner(b.Owner)
	}
	m.wolfBorn(r, baby, b)
	// createBornActor adds the parents' player love causes to the baby's
	// trust set after its born event.
	baby.m.Trust(b.Trusted[0], b.Trusted[1])
	if !m.breedAllowed(r, baby, b.Partner, b.LoveCause) || !baby.spawn(r, SpawnBreeding) {
		return nil
	}
	if baby.m.Type() == entityname.Mule {
		if p := m.s.ownerPlayer(r, b.LoveCause); p != nil {
			p.awardAchievement(protocol.AchievementArtificialSelection)
		}
	}
	return baby.m.Snapshot()
}

// birthPlace is where a baby of the mob starts, bred or from a spawn egg: the middle of its block.
func (m *Mob) birthPlace() mgl32.Vec3 { return blockCenter(world.BlockAt(m.entity.Position())) }

// Experience drops experience orbs at the mob. It needs the doMobLoot game rule.
func (m *Mob) Experience(_ *mob.Mob, amount int32) {
	if r := m.entity.Region(); r != nil && m.s.mobLoot() {
		m.s.SpawnExperience(r, m.entity.Position(), amount)
	}
}

// LeashDropped drops the lead at the mob when its leash came off with one.
func (m *Mob) LeashDropped(_ *mob.Mob, dropLead bool) {
	r := m.entity.Region()
	if r == nil || !dropLead {
		return
	}
	m.s.spawnMobDrop(r, ItemStack{Name: itemname.Lead, Count: 1}, m.entity.Position())
}

// feedMob is the ageable and breedable part of a player's use on a mob: the mob takes the
// held item, which is used up (not in creative) or turns into the component's
// transform_to_item. True if the mob took it.
func (p *Player) feedMob(o *Mob) bool {
	held := p.inventory.Held()
	if held.Empty() {
		return false
	}
	result, ok := o.m.Feed(actorOf(p.entity), mob.HeldItem{Name: held.Name})
	if !ok {
		return false
	}
	// A healing item shows as eaten, like a trust item; that BDS sends the same event for
	// it is assumed, not read.
	if o.m.TakeHealFed() {
		p.showFeed(o, held)
	}
	p.useFed(result)
	return true
}

// useFed uses up the held item a mob took, or swaps it for what it turns into.
func (p *Player) useFed(result string) {
	if result != "" {
		p.takeFilled(p.turnedInto(result))
	} else {
		p.useUpHeld()
	}
	p.flush()
}

// leashMob is the leashable part of a player's use on a mob: a lead ties an unleashed (or
// stealable) mob to the player and is used up outside creative; the player holding a mob's
// leash takes it off, and the lead drops.
func (p *Player) leashMob(o *Mob) bool {
	held := p.inventory.Held()
	actor, hand := actorOf(p.entity), mob.HeldItem{Name: held.Name}
	switch o.m.LeashInteraction(actor, hand) {
	case state.LeashNone:
		return false
	case state.LeashAttach:
		if !p.leashAllowed(o, true) {
			// Refused, the use is over and the lead kept.
			p.sendHeld()
			return true
		}
	case state.LeashDetach:
		if !p.leashAllowed(o, false) {
			return true
		}
	}
	a, ok := o.m.LeashInteract(actor, hand)
	if !ok {
		return false
	}
	if a == state.LeashAttach {
		p.useUpHeld()
	}
	p.flush()
	return true
}

// dropLeashOnDeath takes the leash off a mob that died and drops the lead where it fell,
// whatever held it (a player or a knot), as a dying actor drops its leash in BDS. It runs
// straight away, not through the mob's queued ops, which stop once it is dead.
func (m *Mob) dropLeashOnDeath(r *world.Region) {
	holder := m.m.LeashHolder()
	m.m.SetLeashHolder(behavior.NoID)
	if r == nil {
		return
	}
	m.ActorEventData(m.m, packet.ActorEventLeashDestroyed, 0)
	at := m.entity.Position()
	k := m.s.knotByID(r, holder)
	if k != nil {
		// Tied to a fence, the lead drops at the knot.
		at = k.entity.Position()
	}
	m.s.spawnMobDrop(r, ItemStack{Name: itemname.Lead, Count: 1}, at)
	if k != nil {
		k.removeIfEmpty(r)
	}
}

// takeChildren removes the mobs of r it holds the leash of, leads and all, as it despawns, when its
// definition says so: a wandering trader's llamas.
func (m *Mob) takeChildren(r *world.Region) {
	if r == nil || !m.m.TakesChildren() {
		return
	}
	for _, o := range m.s.leashedTo(r, m.m.ID()) {
		m.s.takeOut(o.entity, RemoveDespawned)
	}
}

// dropLeashes frees every mob the player leads, each dropping its lead: the player died, left
// or changed dimension.
func (p *Player) dropLeashes(r *world.Region) {
	if r == nil {
		return
	}
	for _, o := range p.s.leashedTo(r, behavior.ID(p.uniqueID)) {
		o.m.Unleash(true)
	}
	for _, b := range p.s.boatsLeashedTo(r, behavior.ID(p.uniqueID)) {
		b.unleash(r, true)
	}
}

// wolfBorn is the wolf's own birth step (matches BDS): a pup with a partner wolf and an owner
// in the world takes the partner's collar colour. The owner is looked for in the parent's
// region only.
func (m *Mob) wolfBorn(r *world.Region, baby *Mob, b state.Birth) {
	if owner := baby.m.Owner(); baby.m.Type() != entityname.Wolf || !m.s.ownerLoaded(owner) {
		return
	}
	if partner := m.s.Mob(r, b.Partner); partner != nil && partner.Type() == entityname.Wolf {
		baby.m.SetColor(partner.Color())
	}
}

// ownerLoaded reports whether an owner is online, in any dimension. Only a player can tame,
// so a wolf's owner is always a player.
func (s *Host) ownerLoaded(id behavior.ID) bool {
	if id == behavior.NoID {
		return false
	}
	for _, p := range s.Online() {
		if p.entity != nil && behavior.ID(p.entity.UniqueID()) == id {
			return true
		}
	}
	return false
}
