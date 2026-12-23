package player

import (
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/protocol/packet"
)

// Numbers of BDS 1.26.60's totem.
const (
	// totemHealth is the health a totem leaves.
	totemHealth = 1
)

// totemEffects are the effects a totem gives, in BDS's order.
func totemEffects() []ActiveEffect {
	return []ActiveEffect{
		{ID: EffectRegeneration, Amplifier: 1, Duration: 900},
		{ID: EffectAbsorption, Amplifier: 1, Duration: 100},
		{ID: EffectFireResistance, Amplifier: 0, Duration: 800},
	}
}

// PlayerTotemEvent fires when a totem is about to save a player. Health and Effects
// may be changed; Cancel lets the player die and keeps the totem.
type PlayerTotemEvent struct {
	Cancellable
	Player *Player
	Source DamageSource
	// Health is what the player is left with.
	Health float32
	// Effects replace the ones it had.
	Effects []ActiveEffect
}

// OnPlayerTotem listens to totems saving players.
func OnPlayerTotem(s *Setup, fn func(e *PlayerTotemEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.totemEv, fn, p, opts...)
}

// TotemFunc saves a player a hit would kill; false if it dies. The player's health and
// absorption are still what they were before the hit.
type TotemFunc func(p *Player, src DamageSource) bool

// inHand is the item called name the player holds in either hand: the offhand first, then the
// held item, nil if neither has it.
func (inv *playerItems) inHand(name string) *ItemStack {
	if s := &inv.offhand[0]; s.Name == name {
		return s
	}
	if s := &inv.main[inv.held]; s.Name == name {
		return s
	}
	return nil
}

// heldTotem is the totem that would save the player: the offhand first, then the held
// item, as BDS looks for it.
func (p *Player) heldTotem() *ItemStack { return p.inventory.inHand(itemname.TotemOfUndying) }

// vanillaTotem is BDS's totem: not against the void or self destruction. The player
// is left with its totem health and, on top, the absorption it had before the hit (measured on
// BDS 1.26.70), loses its effects and gets the totem's, those who
// see it get the event and the sound, and one totem is gone.
func vanillaTotem(p *Player, src DamageSource) bool {
	if src.Cause == DamageVoid || src.Cause == DamageSelfDestruct {
		return false
	}
	totem := p.heldTotem()
	if totem == nil {
		return false
	}
	health, effects := p.Tuning(TuneTotemHealth)+p.Absorption(), totemEffects()
	if g := p.s.game; g.totemEv.Has() {
		e := PlayerTotemEvent{Player: p, Source: src, Health: health, Effects: effects}
		g.totemEv.fire(&e)
		if e.Cancelled() {
			return false
		}
		health, effects = e.Health, e.Effects
	}
	p.SetHealth(health)
	p.ClearEffects()
	for _, e := range effects {
		p.AddEffect(e.ID, e.Amplifier, e.Duration)
	}
	if r := p.entity.Region(); r != nil {
		at, pos := p.eyeBlock(), p.entity.Position()
		r.Broadcast(at, actorEvent(p.runtimeID, packet.ActorEventTalismanActivate), nil)
		r.Broadcast(at, &packet.LevelEvent{EventType: packet.LevelEventSoundTotemUsed, Position: pos}, nil)
	}
	p.consumeTotem(totem)
	return true
}

// consumeTotem takes the totem that saved the player out of its slot. BDS empties the
// slot whatever the count; totems do not stack.
func (p *Player) consumeTotem(totem *ItemStack) {
	offhand := totem == &p.inventory.offhand[0]
	*totem = ItemStack{}
	if offhand {
		p.sendOffhand()
	} else {
		p.sendHeld()
	}
	p.sendEquipment()
}
