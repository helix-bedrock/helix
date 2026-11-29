package mob

// markerSpawnEgg is minecraft:spawn_egg_interaction: the mob's own spawn egg used on it
// makes a baby of it (the engine's work, player/mobspawnegg.go).
const markerSpawnEgg = "minecraft:spawn_egg_interaction"

// HasSpawnEggInteraction reports minecraft:spawn_egg_interaction.
func (m *Mob) HasSpawnEggInteraction() bool {
	return m.states != nil && m.states.Markers[markerSpawnEgg]
}
