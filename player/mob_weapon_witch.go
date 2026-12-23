package player

import (
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/protocol/packet"
)

// witchSpellChance is the chance each tick that a witch shows its spell particles, matching
// BDS's witch tick (ActorEvent 24, which the client draws as witchspell particles).
const witchSpellChance = 0.00075

// tickWitch is the witch's own tick: now and then its spell particles.
func (m *Mob) tickWitch() {
	if m.m.Type() != entityname.Witch || m.entity == nil {
		return
	}
	if (mobRand{}).Float32() < witchSpellChance {
		m.actorEvent(packet.ActorEventWitchHatMagic)
	}
}

// actorEvent sends an ActorEvent with data 0 from the mob to those who see it.
func (m *Mob) actorEvent(event uint8) {
	if m.entity == nil || m.entity.Region() == nil {
		return
	}
	m.entity.Send(&packet.ActorEvent{EntityRuntimeID: m.entity.RuntimeID(), EventType: event})
}
