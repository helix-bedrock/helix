package world_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// The packet names the dimension the particle is in, and none for no dimension.
func TestParticlePacket(t *testing.T) {
	nether := regiontest.OpenFlat(t, regtest.Vanilla(t), func(c *world.Config) { c.Dim = mcdb.Nether })
	pk := world.ParticlePacket(nether, "minecraft:heart_particle", mgl32.Vec3{1, 2, 3})
	if pk.Dimension != byte(mcdb.Nether) || pk.EntityUniqueID != -1 || pk.Position != (mgl32.Vec3{1, 2, 3}) || pk.ParticleName != "minecraft:heart_particle" {
		t.Errorf("packet %+v", pk)
	}
	if pk := world.ParticlePacket(nil, "x", mgl32.Vec3{}); pk.Dimension != 0 {
		t.Errorf("no dimension: %+v", pk)
	}
}

// Offsets stay within the spread on each axis, an axis without spread is not moved, and
// they do move.
func TestSpreadOffset(t *testing.T) {
	spread := mgl32.Vec3{0.5, 0, 3}
	moved := false
	for range 1000 {
		o := world.SpreadOffset(spread)
		if o[0] < -0.5 || o[0] > 0.5 || o[1] != 0 || o[2] < -3 || o[2] > 3 {
			t.Fatalf("offset %v outside %v", o, spread)
		}
		moved = moved || o[0] != 0
	}
	if !moved {
		t.Error("never moved")
	}
	if o := world.SpreadOffset(mgl32.Vec3{}); o != (mgl32.Vec3{}) {
		t.Errorf("no spread moved by %v", o)
	}
}
