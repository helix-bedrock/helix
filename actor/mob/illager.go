package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// The hooks of hold_ground (behavior.Holder, the pillager), send_event (behavior.EventSender,
// the evoker's spells) and knockback_roar (behavior.Roarer, the ravager). BDS 1.26.60 gives
// every mob a look control. The ambient sound is the level sound event named by actor
// data 110, at attach point 3; a baby whose sound is ambient plays ambient.baby. A spell
// writes its colour to actor data 77.

const (
	// dataSpellColor is the actor data key of the spell particle colour.
	dataSpellColor = protocol.EntityDataKeyDataSpellCastingColor
)

// HasLookControl implements behavior.Holder: every mob has a look control.
func (m *Mob) HasLookControl() bool { return true }

// AmbientSound implements behavior.Holder. The other sounds BDS picks
// (12, 492) for components Helix's mobs do not have yet are not chosen.
func (m *Mob) AmbientSound() {
	if m.isParrot() {
		m.parrotAmbient()
		return
	}
	m.ambientSound()
}

// ambientSound is Actor's ambient sound.
func (m *Mob) ambientSound() {
	name, _ := m.stringData(state.DataAmbientEvent)
	if m.screamer() {
		name = packet.SoundEventAmbientScreamer
	}
	n, ok := m.rt.sounds[name]
	if !ok {
		return
	}
	if name == packet.SoundEventAmbient && m.Baby() {
		if b, ok := m.rt.sounds[packet.SoundEventAmbientBaby]; ok {
			n = b
		}
	}
	m.PlaySoundAt(n, m.AttachPos(attachHead))
}

// stringData is a string actor data value the mob's components wrote.
func (m *Mob) stringData(key int) (string, bool) {
	for _, d := range m.data {
		if d.Key == key {
			s, ok := d.Value.(string)
			return s, ok
		}
	}
	return "", false
}

// SendEvent implements behavior.EventSender: the event fires on the other mob at Apply.
func (m *Mob) SendEvent(to behavior.ID, event string) {
	m.do(op{kind: opMobEvent, id: to, name: event, other: m.id})
}

// SetSpellColor implements behavior.EventSender and behavior.Summoner.
func (m *Mob) SetSpellColor(argb int32) { m.setData(dataSpellColor, argb) }

// RoarHurt implements behavior.Roarer: the hit lands at Apply through the engine's hurt,
// which runs the target's own immunity checks.
func (m *Mob) RoarHurt(a behavior.Actor, damage float32) {
	m.do(op{kind: opHurtBy, id: a.ID(), n: causeEntityExplosion, amount: damage})
}
