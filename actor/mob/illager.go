package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/itemname"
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
	m.do(op{kind: opHurtBy, id: a.ID(), n: CauseEntityExplosion, amount: damage})
}

// The mob side of behavior.charge_held_item (pillagers and piglins loading crossbows), as BDS
// 1.26.60 runs it, its loading sounds included. The loaded arrow is kept as the mob's charged flag, not in the engine's stack.

// The crossbow loading sounds (level sound events): start, middle and end, each 4 later with
// Quick Charge.
const (
	soundCrossbowQuickOffset = 4
	// crossbowFullLoad is a crossbow's load time without Quick Charge.
	crossbowFullLoad = 25
	// chargeFull is the charge amount of a full charge.
	chargeFull = 127
)

// Chargeable implements behavior.Charger: only the crossbow can be charged.
func (m *Mob) Chargeable(it behavior.Item) bool { return it.Name == itemname.Crossbow }

// Charged implements behavior.Charger: a crossbow the mob has loaded.
func (m *Mob) Charged(it behavior.Item) bool { return it.Name == itemname.Crossbow && m.charged }

// LoadCharge implements behavior.Charger: the crossbow is loaded with the ammo.
func (m *Mob) LoadCharge(it, _ behavior.Item) behavior.Item {
	if it.Name == itemname.Crossbow {
		m.charged = true
	}
	return it
}

// ChargeTick implements behavior.Charger: the loading sounds when the use time left reaches
// 90%, 50% and 10% of the load time, from the middle of the mob and with no entity type.
func (m *Mob) ChargeTick(it behavior.Item) {
	d := m.UseDuration(it)
	left := m.chargeUseLeft(it, d)
	var sound int
	switch {
	case left == int32(0.9*float32(d)):
		sound = soundCrossbowLoadingStart
	case left == int32(0.5*float64(d)):
		sound = soundCrossbowLoadingMiddle
	case left == int32(float32(d)*0.1):
		sound = soundCrossbowLoadingEnd
	default:
		return
	}
	if d != crossbowFullLoad {
		sound += soundCrossbowQuickOffset
	}
	m.do(op{kind: opBodySound, name: SoundName(sound)})
}

// chargeUseLeft matches BDS: the load time scaled by the charge
// still to go, 0 once the charge pose is up or the crossbow is loaded.
func (m *Mob) chargeUseLeft(it behavior.Item, d int32) int32 {
	if m.Flag(behavior.FlagCharged) || m.Charged(it) || !m.Chargeable(it) {
		return 0
	}
	return d * (chargeFull - int32(m.chargeAmount)) / chargeFull
}

var _ behavior.Charger = (*Mob)(nil)

// The level sound events played here, by number.
var (
	// soundCrossbowLoadingStart is the crossbow loading start sound.
	soundCrossbowLoadingStart = soundNumber(packet.SoundEventCrossbowLoadingStart)
	// soundCrossbowLoadingMiddle is the crossbow loading middle sound.
	soundCrossbowLoadingMiddle = soundNumber(packet.SoundEventCrossbowLoadingMiddle)
	// soundCrossbowLoadingEnd is the crossbow loading end sound.
	soundCrossbowLoadingEnd = soundNumber(packet.SoundEventCrossbowLoadingEnd)
)
