package registry

import (
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/protocol/packet"
)

// Inside is the state of a Setup that the tests in test/ look at to compare the packets the
// registry builds itself with BDS's own.
type Inside struct {
	// VanillaBiomes and VanillaEntities are BDS's packets, as Vanilla loaded them.
	VanillaBiomes   *packet.BiomeDefinitionList
	VanillaEntities *packet.AvailableActorIdentifiers
	// EntitiesChanged makes Freeze build the entity packet itself instead of sending BDS's.
	EntitiesChanged *bool
	// BuildBiomes builds the biome packet from a frozen table.
	BuildBiomes func(*Biomes) *packet.BiomeDefinitionList
}

// Inside gives the engine's own tests the Setup's private state. A Key that is not valid gets
// an empty Inside.
func (s *Setup) Inside(k inside.Key) Inside {
	if !k.Valid() {
		return Inside{}
	}
	return Inside{
		VanillaBiomes: s.s.vanillaBiomes, VanillaEntities: s.s.vanillaEntities, EntitiesChanged: &s.s.entitiesChanged,
		BuildBiomes: func(b *Biomes) *packet.BiomeDefinitionList { return s.buildBiomePacket(b.biomes) },
	}
}
