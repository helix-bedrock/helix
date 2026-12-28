package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

// TestSpawnDataOfComponents checks what a mob's AddActor tells of its components: whether falls hurt
// it, where it is clicked, whether it floats, its steps and its inventory.
func TestSpawnDataOfComponents(t *testing.T) {
	t.Parallel()
	p, d, _ := cartWorld(t, blockname.Stone, nil)
	p.s.setUpMobs()
	for typ, want := range map[string]protocol.EntityMetadata{
		entityname.Cow:     {protocol.EntityDataKeyFallDamageMultiplier: float32(1), protocol.EntityDataKeyContainerType: byte(0)},
		entityname.Bat:     {protocol.EntityDataKeyFallDamageMultiplier: float32(0)},
		entityname.Goat:    {protocol.EntityDataKeyFallDamageMultiplier: float32(1)},
		entityname.Strider: {protocol.EntityDataKeyMovementSoundDistanceOffset: float32(0.6)},
		entityname.Horse:   {protocol.EntityDataKeyIsBuoyant: byte(1), protocol.EntityDataKeyJumpDuration: byte(0)},
		entityname.Piglin:  {protocol.EntityDataKeyContainerType: byte(247), protocol.EntityDataKeyContainerSize: int32(8)},
	} {
		m := spawnSettled(t, p, d, typ)
		var md protocol.EntityMetadata
		runIn(t, d, func(*world.Region) { md = m.metadata() })
		for k, v := range want {
			if md[k] != v {
				t.Errorf("%s: actor data %d is %v, want %v", typ, k, md[k], v)
			}
		}
	}
}
