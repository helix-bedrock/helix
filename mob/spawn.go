package mob

import (
	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/helix-data/entityname"
)

// The zombie family's random spawn bonus, BDS 1.26.70 (helix-memory research note
// attributes-modifiers-1.26.70, section 6.1): a zombie, husk or drowned that the world spawns
// gets a little knockback resistance and, sometimes, a longer follow range, both saved with
// it. Zombie villagers and piglins get none. BDS has no leader or reinforcement bonus.

// spawnBonusID is BDS's UUID of the "RandomSpawnBonus" modifiers, one on each attribute.
var spawnBonusID = attribute.MustUUID("C30FCD33-1E56-46A0-B46E-D73DDF6972FD")

// spawnBonusName is the spawn bonus modifiers' name, as BDS labels them.
const spawnBonusName = "RandomSpawnBonus"

// The spawn bonus numbers.
const (
	// spawnBonusKnockback is the most knockback resistance the bonus adds (times a random
	// 0 to 1).
	spawnBonusKnockback = 0.05
	// spawnBonusRange is the follow range roll's scale: a random 0 to 1 times it, kept only
	// above spawnBonusRangeMin, multiplies the range by one plus itself.
	spawnBonusRange    = 1.5
	spawnBonusRangeMin = 1.0
)

// AddSpawnBonus gives a zombie, husk or drowned BDS's random spawn bonus: knockback
// resistance plus a random 0 to 0.05 (add, on the value), then a roll of 0 to 1.5 that, when
// above 1, multiplies the follow range by one plus the roll (multiply total). Both modifiers
// are saved. Other types are left as they are. BDS gives it when a mob is initialised as
// spawned; Helix gives it to the world's natural spawns only (whether /summon and spawn
// eggs count in BDS was not read). Runs: the mob's region, before it is in the world.
func (m *Mob) AddSpawnBonus() {
	switch m.typ {
	case entityname.Zombie, entityname.Husk, entityname.Drowned:
	default:
		return
	}
	m.knockback.PutModifier(attribute.Modifier{
		ID: spawnBonusID, Name: spawnBonusName, Amount: m.rnd.NextFloat() * spawnBonusKnockback,
		Operation: attribute.OperationAdd, Operand: attribute.OperandValue, Saved: true,
	})
	if r := m.rnd.NextFloat() * spawnBonusRange; r > spawnBonusRangeMin {
		m.followRange.PutModifier(attribute.Modifier{
			ID: spawnBonusID, Name: spawnBonusName, Amount: r,
			Operation: attribute.OperationMultiplyTotal, Operand: attribute.OperandValue, Saved: true,
		})
	}
}

// markerSpawnEgg is minecraft:spawn_egg_interaction: the mob's own spawn egg used on it
// makes a baby of it (the engine's work, player/mob_interact_mobspawnegg.go).
const markerSpawnEgg = "minecraft:spawn_egg_interaction"

// HasSpawnEggInteraction reports minecraft:spawn_egg_interaction.
func (m *Mob) HasSpawnEggInteraction() bool {
	return m.states != nil && m.states.Markers[markerSpawnEgg]
}
