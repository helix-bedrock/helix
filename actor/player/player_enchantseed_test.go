package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix/world"
)

// TestEnchantSeedAtJoin checks that a joining client is told the seed its enchanting table options
// will come from, and that the seed stays until the player enchants.
func TestEnchantSeedAtJoin(t *testing.T) {
	t.Parallel()
	p, d, _ := cartWorld(t, "minecraft:stone", nil)
	p.dim = d
	onRegion(d, func(*world.Region) {
		told := p.startGame(mgl32.Vec3{}, protocol.BlockPos{}, world.Rotation{}).EnchantmentSeed
		if !p.enchant.seeded || told != p.EnchantSeed() {
			t.Errorf("told %d, the table uses %d", told, p.EnchantSeed())
		}
	})
}
