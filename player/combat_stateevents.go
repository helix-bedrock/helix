package player

import (
	"github.com/helix-bedrock/protocol/packet"
)

// HealReason is why a player regains health.
type HealReason int

// The heal reasons.
const (
	// HealFood is natural regeneration from a nearly full hunger bar, paid for with
	// exhaustion.
	HealFood HealReason = iota
	// HealPeaceful is the peaceful difficulty giving health back.
	HealPeaceful
	// HealRegeneration is the Regeneration effect.
	HealRegeneration
	// HealInstant is Instant Health: a potion, a splash or an arrow.
	HealInstant
)

// HealEvent fires when a player is about to regain health. Cancelled, it does not, and natural
// regeneration costs no exhaustion; Amount may be changed. SetHealth fires none. Runs: the
// player's region.
type HealEvent struct {
	Cancellable
	Player *Player
	Amount float32
	Reason HealReason
}

// OnHeal listens to players regaining health.
func OnHeal(s *Setup, fn func(e *HealEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.healEv, fn, p, opts...)
}

// heal gives the player amount health for reason unless a HealEvent listener refuses it;
// false if one did.
func (p *Player) heal(amount float32, reason HealReason) bool {
	if ev := &p.s.game.healEv; ev.Has() {
		e := HealEvent{Player: p, Amount: amount, Reason: reason}
		ev.fire(&e)
		if e.Cancelled() {
			return false
		}
		amount = e.Amount
	}
	p.SetHealth(p.Health() + amount)
	return true
}

// EffectAction is what happens to a player's effect.
type EffectAction int

// The effect actions.
const (
	// EffectAdded is an effect the player did not have.
	EffectAdded EffectAction = iota
	// EffectChanged is an effect it has, which the new one merges with.
	EffectChanged
	// EffectRemoved is an effect taken away: RemoveEffect, milk, dying...
	EffectRemoved
	// EffectExpired is an effect that ran out.
	EffectExpired
)

// EffectEvent fires when a player is about to be given an effect or lose one. Cancelled, an
// effect added or changed is not given and one removed stays; one that ran out goes anyway.
// For one given, Effect may be changed (but not its ID). Instant effects (Instant Health,
// Instant Damage...) are never had, so they fire none. Runs: the player's region.
type EffectEvent struct {
	Cancellable
	Player *Player
	Effect ActiveEffect
	Action EffectAction
}

// OnEffect listens to players' effects coming and going.
func OnEffect(s *Setup, fn func(e *EffectEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.effectEv, fn, p, opts...)
}

// effectGiven fires the EffectEvent of e given to the player; false if a listener refused it.
func (p *Player) effectGiven(e *ActiveEffect) bool {
	ev := &p.s.game.effectEv
	if !ev.Has() {
		return true
	}
	action := EffectAdded
	if _, had := p.effects.Amplifier(e.ID); had {
		action = EffectChanged
	}
	ee := EffectEvent{Player: p, Effect: *e, Action: action}
	ev.fire(&ee)
	if ee.Cancelled() {
		return false
	}
	id := e.ID
	*e = ee.Effect
	e.ID = id
	return true
}

// effectTaken fires the EffectEvent of the player's effect id going for action; false if a
// listener kept an effect removed.
func (p *Player) effectTaken(id int32, action EffectAction) bool {
	ev := &p.s.game.effectEv
	if !ev.Has() {
		return true
	}
	ee := EffectEvent{Player: p, Action: action}
	for _, e := range p.effects {
		if e.ID == id {
			ee.Effect = e
			break
		}
	}
	ev.fire(&ee)
	return action == EffectExpired || !ee.Cancelled()
}

// ItemDamageEvent fires when an item of the player's is about to take damage from use (a
// tool breaking blocks, a weapon hitting, armour hit, an elytra flying...), after Unbreaking
// let it. Cancelled, it takes none; Damage may be changed. Runs: the player's region.
type ItemDamageEvent struct {
	Cancellable
	Player *Player
	// Item is the item as it is before the damage.
	Item   ItemStack
	Damage int32
}

// OnItemDamage listens to players' items taking damage.
func OnItemDamage(s *Setup, fn func(e *ItemDamageEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.itemDamageEv, fn, p, opts...)
}

// ItemBreakEvent fires when an item of the player's broke from damage. Runs: the player's
// region.
type ItemBreakEvent struct {
	Player *Player
	// Item is the item as it was before it broke.
	Item ItemStack
}

// OnItemBreak listens to players' items breaking.
func OnItemBreak(s *Setup, fn func(e *ItemBreakEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.itemBreakEv, fn, p, opts...)
}

// EmoteEvent fires when a player plays an emote, before those who see it are shown it.
// Cancelled, they are not; its own client plays it anyway. Runs: the player's region.
type EmoteEvent struct {
	Cancellable
	Player *Player
	// Emote is the emote's ID, a UUID.
	Emote string
}

// OnEmote listens to players' emotes.
func OnEmote(s *Setup, fn func(e *EmoteEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.emoteEv, fn, p, opts...)
}

// emoteEvery is the fewest ticks between two emotes of a player shown to the others. Helix's
// own rule: a client sending emotes in a loop would flood everyone near with relays.
const emoteEvery = 10

// maxEmoteID is the longest emote ID shown to the others, in bytes. Helix's own rule, beyond BDS: an ID is a
// UUID of 36 characters, and what a client sends as one goes to everyone near.
const maxEmoteID = 64

// handleEmote shows the others a player's emote, flagged as sent by the server. The relay is
// Helix's own, not yet checked against BDS's handler: only the player's own emotes, at most
// one every emoteEvery ticks.
func handleEmote(p *Player, pk *packet.Emote) {
	if p.entity == nil || p.dead() || pk.EntityRuntimeID != p.runtimeID || pk.EmoteID == "" || len(pk.EmoteID) > maxEmoteID {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	now := r.CurrentTick()
	if p.emoted && now-p.lastEmote < emoteEvery {
		return
	}
	p.emoted, p.lastEmote = true, now
	if ev := &p.s.game.emoteEv; ev.Has() {
		e := EmoteEvent{Player: p, Emote: pk.EmoteID}
		ev.fire(&e)
		if e.Cancelled() {
			return
		}
	}
	r.Broadcast(p.eyeBlock(), &packet.Emote{
		EntityRuntimeID: p.runtimeID, EmoteID: pk.EmoteID, EmoteLength: pk.EmoteLength, XUID: p.xuid,
		PlatformID: p.conn.Client().PlatformOnlineID, Flags: packet.EmoteFlagServerSide | pk.Flags&packet.EmoteFlagMuteChat,
	}, p.viewer)
}
