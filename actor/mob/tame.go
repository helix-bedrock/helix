package mob

import (
	"slices"
	"sync/atomic"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/actor/mob/horse"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Taming, trusting, healing and sitting: the interactions a player's use on a mob runs, as
// BDS 1.26.60 runs them (its list of interactions is tried in order, and the first
// component that offers one wins). The engine calls these in that order and does the item
// work.

// Owner is the entity that tamed the mob, behavior.NoID for none.
func (m *Mob) Owner() behavior.ID { return m.owner }

// SetOwner makes an entity the mob's owner and shows it to those who see the mob, as
// BDS does. Loading a saved owner calls it too.
func (m *Mob) SetOwner(id behavior.ID) {
	m.owner = id
	m.setData(protocol.EntityDataKeyOwner, int64(id))
}

// TameHooks lets the engine or a plugin refuse a tame once the roll took: refused, the try
// fails as a lost roll does. Hooks that do not implement it allow every tame.
type TameHooks interface {
	MayTame(m *Mob, player behavior.Actor) bool
}

// Tame is a player trying to tame the mob with the item in hand, as BDS 1.26.60's
// TameableComponent (getInteraction, its callback): a mob that is not
// tame yet takes one of tame_items, then tames with the probability or sends the failed
// event. It returns the item the used one turns into ("" to use it up). Runs: the mob's
// region.
func (m *Mob) Tame(player behavior.Actor, h state.Hand) (result string, ok bool) {
	if m.states == nil || m.states.Tameable == nil || m.stateEnv.Self == nil || player == nil || m.Dead() {
		return "", false
	}
	t := m.states.Tameable
	if k, ok := m.hooks.(TameHooks); ok {
		m.stateEnv.CanTame = func(p behavior.Actor) bool { return k.MayTame(m, p) }
		defer func() { m.stateEnv.CanTame = nil }()
	}
	i := t.Feed(&m.stateEnv, player, h)
	if i < 0 {
		return "", false
	}
	if m.class.sitsTamed && m.Flag(behavior.FlagTamed) {
		m.SetFlag(behavior.FlagSitting, true)
	}
	return t.Config().TameItems[i].Result, true
}

// FeedTrust is a player feeding a mob with minecraft:trusting, as BDS 1.26.60's
// TrustingComponent (getInteraction, its callback): a mob that does not
// trust yet takes one of trust_items and trusts with the probability. The engine shows the
// eating first and uses up the item. Runs: the mob's region.
func (m *Mob) FeedTrust(h state.Hand) bool {
	if m.states == nil || m.states.Trusting == nil || m.stateEnv.Self == nil || m.Dead() {
		return false
	}
	c := m.states.Trusting
	if state.TrustingInteraction(stateMob{m}, c, h) == "" {
		return false
	}
	state.TryTrust(&m.stateEnv, c)
	return true
}

// Heal is a player feeding a mob with minecraft:healable one of its items: it heals and may
// get the item's effects. The engine uses up the item. Runs: the mob's region.
func (m *Mob) Heal(h state.Hand) bool {
	_, ok := m.healWith(h)
	return ok
}

// healWith is Heal, and returns what the fed item turns into ("" to use it up).
func (m *Mob) healWith(h state.Hand) (result string, ok bool) {
	if m.states == nil || m.states.Healable == nil || m.stateEnv.Self == nil || m.Dead() {
		return "", false
	}
	i := m.states.Healable.Feed(&m.stateEnv, h)
	if i < 0 {
		return "", false
	}
	return m.states.Healable.Config().Items[i].Result, true
}

// FeedMount is a player using an item on an unridden mob with minecraft:tamemount: a feed
// item raises its temper (the engine uses it up), an auto-reject item is refused.
func (m *Mob) FeedMount(h state.Hand) (state.MountResult, bool) {
	if m.states == nil || m.states.Tamemount == nil || m.stateEnv.Self == nil || m.Dead() {
		return state.InteractNone, false
	}
	r, _ := m.states.Tamemount.Feed(&m.stateEnv, h)
	if r == state.InteractReject {
		// A packet capture of BDS 1.26.60 shows each use of an auto_reject_items item
		// (a saddle on a wild horse) running the refusal.
		stateMob{m}.MakeMad()
	}
	return r, r != state.InteractNone
}

// ToggleSit is a player's use on a mob with minecraft:sittable: its owner makes it sit or
// stand (state.Sit). Runs: the mob's region.
func (m *Mob) ToggleSit(player behavior.Actor) bool {
	if m.states == nil || m.states.Sittable == nil || m.stateEnv.Self == nil || m.Dead() {
		return false
	}
	return state.Sit(&m.stateEnv, m.states.Sittable, player)
}

// The horse's refusal, as BDS 1.26.60 runs it: it stands up (actor flag 39, and on the
// server a stand counter set to 1, which the horse's movement counts down and clears, see
// standTick), raises
// horse flag 128 for 30 ticks (counted down in the horse's tick) and
// plays the mad sound (LevelSoundEvent 19) at its head.
const (
	flagStanding   = protocol.EntityDataFlagStanding
	dataHorseFlags = protocol.EntityDataKeyHorseFlags
	horseFlagGraze = 32
	horseFlagMad   = 128
	madTicks       = 30
)

// MakeMad is the mount throwing its rider (state.Mob).
func (s stateMob) MakeMad() {
	if s.class.llama {
		// BDS 1.26.60's llama only plays the mad sound at its head when taming fails.
		s.do(op{kind: opSound, n: int32(SoundMad), at: s.AttachPos(attachHead)})
		return
	}
	if !s.class.horse {
		return
	}
	s.StandUp()
	s.madTime = 1
	s.setHorseFlags(horseFlagMad, true)
	s.do(op{kind: opSound, n: int32(SoundMad), at: s.AttachPos(attachHead)})
}

// horseDied is the horse class's death before the mob's, as BDS 1.26.60: the mad flag
// goes on and its count starts, without the rear-up or the sound of MakeMad. It runs once,
// from Hurt or, for a death that skipped it, from the first dead tick.
func (m *Mob) horseDied() {
	if m.horseDead || !m.class.horse {
		return
	}
	m.horseDead = true
	m.madTime = 1
	m.setHorseFlags(horseFlagMad, true)
}

// madTick counts the rear-up down. Runs: think.
func (m *Mob) madTick() {
	if m.madTime <= 0 {
		return
	}
	t := m.madTime
	m.madTime++
	if t >= madTicks {
		m.madTime = 0
		m.setHorseFlags(horseFlagMad, false)
	}
}

// standTicks is how long a horse stands: HorsePostTravelSystem ends the stand on the tick
// its counter was already 20.
const standTicks = 20

// StandUp rears a horse up, as it throws its rider or jumps with it. Runs: the mob's region.
func (m *Mob) StandUp() {
	m.SetFlag(flagStanding, true)
	m.standTime = 1
}

// standLanded ends the stand of a horse whose rider's client moved it up by rise as it lands: it stopped
// falling. Runs: the mob's region, outside its think.
func (m *Mob) standLanded(rise float32) {
	landed := m.standFalls && rise >= 0
	m.standFalls = m.standTime > 0 && rise < 0
	if landed && m.standTime > 0 {
		m.standTime = standTicks
	}
}

// standTick is HorsePostTravelSystem's stand step: a standing
// horse's counter goes up each tick, and once it was 20 the counter goes back to 0 and
// actor flag 39 is cleared, so the horse comes down. A landing ends the stand too (standLanded).
// Runs: think.
func (m *Mob) standTick() {
	if m.standTime <= 0 {
		return
	}
	t := m.standTime
	m.standTime++
	if t < standTicks {
		return
	}
	m.standTime = 0
	if m.Flag(flagStanding) {
		m.SetFlag(flagStanding, false)
	}
}

// horseThink is a horse's own AI step: it heals now and then, and grazes where it stands on grass.
func (m *Mob) horseThink() {
	if m.Dead() || m.v.r == nil {
		return
	}
	if horse.Heals(m.v.rnd) {
		m.hp.SetValue(min(m.hp.Value()+horse.Heal, m.hp.Max()))
	}
	below := blockOf(m.body.Pos)
	below.Y--
	may := len(m.Riders()) == 0 && m.rt.Blocks.reg.Name(m.v.block(below, 0)) == blockname.GrassBlock
	m.setHorseFlags(horseFlagGraze, m.graze.Tick(m.v.rnd, may, m.nv != nil && !m.nv.Done()))
}

// setHorseFlags sets or clears bits of actor data 16, the horse flags.
func (m *Mob) setHorseFlags(bits int64, on bool) {
	var cur int64
	for _, d := range m.data {
		if v, ok := d.Value.(int64); ok && d.Key == dataHorseFlags {
			cur = v
		}
	}
	if on {
		cur |= bits
	} else {
		cur &^= bits
	}
	m.setData(dataHorseFlags, cur)
}

// DropItem spawns one of the item a descriptor names at the mob,
// at Apply.
func (s stateMob) DropItem(desc string) bool {
	if desc == "" {
		return false
	}
	name, _ := item.Named(desc)
	s.Mob.DropItem(behavior.Item{Name: name, Count: 1})
	return true
}

// Bribe is a player bribing a mob with minecraft:bribeable one of its bribe_items, as BDS
// 1.26.60's BribeableComponent (getInteraction, callback): offered while
// the bribe time and the cooldown are over; a mob not yet bribed gets the bribe time and
// the treasure flag. The engine shows the eating and uses up the item. Runs:
// the mob's region.
func (m *Mob) Bribe(h state.Hand) bool {
	if m.states == nil || m.states.Bribeable == nil || m.stateEnv.Self == nil || m.Dead() {
		return false
	}
	b := m.states.Bribeable
	if !b.Takes(h) {
		return false
	}
	b.Bribe(stateMob{m})
	return true
}

// Give is a player giving a mob with minecraft:giveable the item in hand, as BDS 1.26.60's
// GiveableComponent (getInteraction, callback): the first trigger not
// cooling down that takes the item, when the inventory has room; one of the item (no aux,
// no user data) goes into the inventory and on_give fires. The engine uses up the item.
// BDS adds the item before on_give; here on_give runs first. Runs: the mob's region.
func (m *Mob) Give(player behavior.Actor, name string) bool {
	if m.states == nil || m.states.Giveable == nil || m.stateEnv.Self == nil || m.Dead() || m.items.Inventory == nil {
		return false
	}
	it := behavior.Item{Name: name, Count: 1}
	if m.states.Giveable.Give(&m.stateEnv, player, HeldItem{Name: name}, m.inv.CanAdd(it)) < 0 {
		return false
	}
	m.inv.Add(it)
	return true
}

// The level sound events played here, by number.
var (
	// SoundMad is what a mob that throws its rider and a dragon's growl sound like.
	SoundMad = soundNumber(packet.SoundEventMad)
)

// minecraft:trust (BDS 1.26.60 TrustComponent): the players a mob trusts, which
// defend_trusted_target defends and the "trusts" filter test reads. BDS keeps them in an
// unordered_set; Helix keeps them in the order they were added, so goals that walk them see
// that order, not libc++'s bucket order. A born baby trusts the players who fed its parents
// (createBornActor); BDS saves them as TrustedPlayersAmount and TrustedPlayer<n>
// (save, load).

// hasTrust reports minecraft:trust.
func (m *Mob) hasTrust() bool { return m.hotMarkers&hotTrust != 0 }

// Trusted are the IDs the mob trusts; nil without minecraft:trust.
func (m *Mob) Trusted() []behavior.ID {
	if !m.hasTrust() {
		return nil
	}
	if m.trusted == nil {
		var none [0]behavior.ID
		return none[:]
	}
	return m.trusted
}

// Trust adds the IDs to the trusted set, skipping NoID and ones already in it. Runs: the
// mob's region, outside its think.
func (m *Mob) Trust(ids ...behavior.ID) {
	for _, id := range ids {
		if id != behavior.NoID && !slices.Contains(m.trusted, id) {
			m.trusted = append(m.trusted, id)
		}
	}
	m.snap.trusted = m.trusted
}

// SavedTrust is the trusted set for saving; ok is false without minecraft:trust.
func (m *Mob) SavedTrust() ([]behavior.ID, bool) {
	if m.states == nil {
		return m.trusted, m.trusted != nil
	}
	return m.trusted, m.hasTrust()
}

// trusts is ActorTrustsSubjectTest: the mob has minecraft:trust and its
// set holds the subject.
func trusts(self behavior.Actor, subject behavior.ID) bool {
	switch s := self.(type) {
	case *Mob:
		return s.hasTrust() && slices.Contains(s.trusted, subject)
	case *Snapshot:
		return s.hasTrust && slices.Contains(s.trusted, subject)
	}
	return false
}

// A tamed cat sleeping on its owner's bed (pet_sleep_with_owner) and its gift on waking, as
// BDS 1.26.60: the bed's block entity holds the one pet that claimed it; when the owner
// sleeps through to morning, that pet's minecraft:on_wake_with_owner runs (a cat's adds
// cat_gift_for_owner, whose drop_item_for leaves the gift).

// The mob runs pet_sleep_with_owner.
var _ behavior.PetSleeper = (*Mob)(nil)

// OwnerBed implements behavior.PetSleeper.
func (m *Mob) OwnerBed() (bed, other behavior.Pos, ok bool) {
	if m.v.r == nil {
		return bed, other, false
	}
	return m.rt.Env.OwnerBed(m.v.r, m.owner)
}

// OwnerSleeping implements behavior.PetSleeper.
func (m *Mob) OwnerSleeping() bool {
	return m.v.r != nil && m.rt.Env.OwnerSleeping(m.v.r, m.owner)
}

// ClaimBed implements behavior.PetSleeper.
func (m *Mob) ClaimBed(bed behavior.Pos) bool {
	return m.v.r != nil && m.rt.Env.ClaimBed(m.v.r, bed, m.ID())
}

// TellOwner implements behavior.PetSleeper: the owner is told at Apply (Env.PetSleeps).
func (m *Mob) TellOwner() { m.do(op{kind: opTellOwner}) }

// SetExactPathEnd implements behavior.PetSleeper: the path's last node counts as reached
// only within the squared distance reach2.
func (m *Mob) SetExactPathEnd(reach2 float32) { m.nv.SetLastNodeReach(reach2) }

// SetPathSpeed implements behavior.PetSleeper.
func (m *Mob) SetPathSpeed(s float32) {
	if n := m.Nav(); n != nil {
		n.SetSpeed(s)
	}
}

// SetHeadYaw implements behavior.PetSleeper.
func (m *Mob) SetHeadYaw(yaw float32) { m.headYaw = yaw }

// WakeWithOwner runs the mob's minecraft:on_wake_with_owner: its owner woke in the bed it
// claimed. Runs: owner of the mob's region, outside the think phase.
func (m *Mob) WakeWithOwner() { m.fire(componentname.OnWakeWithOwner, nil) }

// What follows is the engine half of a fed dolphin's hunt for treasure (behavior.TreasureHunter).

// TreasureEnv is what an engine whose worlds have structures implements on its Env.
type TreasureEnv interface {
	// SeekStructures looks for the nearest structure of each kind from a block, and hands what it
	// found to found, once, from any goroutine: the search may take long. Runs: anywhere.
	SeekStructures(d *world.Dimension, kinds []string, from behavior.Pos, found func(at []behavior.Pos))
	// LootChest is a chest in b that nobody opened yet, whose loot is still to be made.
	LootChest(r *world.Region, b behavior.Box) (behavior.Pos, bool)
}

// treasureSites are the structures a search found, nil while it runs.
type treasureSites = atomic.Pointer[[]behavior.Pos]

// SeekTreasure implements behavior.TreasureHunter.
func (m *Mob) SeekTreasure(from behavior.Pos) {
	// A search of its own: one still running from before answers nobody.
	sites := new(treasureSites)
	m.treasure = sites
	found := func(at []behavior.Pos) { sites.Store(&at) }
	if e, ok := m.rt.Env.(TreasureEnv); ok && m.v.r != nil {
		e.SeekStructures(m.v.r.Dimension(), behavior.TreasureStructures[:], from, found)
		return
	}
	found(nil)
}

// TreasureSites implements behavior.TreasureHunter.
func (m *Mob) TreasureSites() (at []behavior.Pos, done bool) {
	if m.treasure == nil {
		return nil, true
	}
	if found := m.treasure.Load(); found != nil {
		return *found, true
	}
	return nil, false
}

// LootChest implements behavior.TreasureHunter.
func (m *Mob) LootChest(b behavior.Box) (behavior.Pos, bool) {
	if e, ok := m.rt.Env.(TreasureEnv); ok && m.v.r != nil {
		return e.LootChest(m.v.r, b)
	}
	return behavior.Pos{}, false
}

// ResetTreasureTimer implements behavior.TreasureHunter: the bribe is over, and the mob takes no
// other until its cooldown is.
func (m *Mob) ResetTreasureTimer() {
	if m.states != nil && m.states.Bribeable != nil {
		m.states.Bribeable.End()
	}
}

var _ behavior.TreasureHunter = (*Mob)(nil)
