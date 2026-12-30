package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/game/portal"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestEndPortalTouchBox puts boxes of the sizes of an armor stand, a player and a boat at the
// edges of an end portal, as measured on BDS 1.26.70 (helix#81): a box goes in only when it is
// more than 0.001 inside the portal's block and below the top of its 0.25 tall shape grown by
// 0.05; a box under the block counts only once it reaches into the block.
func TestEndPortalTouchBox(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	blocks, err := portal.NewBlocks(p.s.reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	p.s.portals = &portal.Portals{Blocks: blocks}
	at := cube.Pos{4, -1, 4}
	onRegion(d, func(r *world.Region) { setNamed(t, p, r, at, blockname.EndPortal, nil) })
	x, y, z := float32(at[0]), float32(at[1]), float32(at[2])
	mid := mgl32.Vec3{x + 0.5, y, z + 0.5}
	for _, c := range []struct {
		name  string
		feet  mgl32.Vec3
		w, h  float32
		touch bool
	}{
		{"stand in the middle", mid, 0.5, 1.975, true},
		{"stand east 0.0005 in", mgl32.Vec3{x + 1 + 0.25 - 0.0005, y, z + 0.5}, 0.5, 1.975, false},
		{"stand east 0.002 in", mgl32.Vec3{x + 1 + 0.25 - 0.002, y, z + 0.5}, 0.5, 1.975, true},
		{"stand west 0.0005 in", mgl32.Vec3{x - 0.25 + 0.0005, y, z + 0.5}, 0.5, 1.975, false},
		{"stand west 0.002 in", mgl32.Vec3{x - 0.25 + 0.002, y, z + 0.5}, 0.5, 1.975, true},
		{"boat north 0.0005 in", mgl32.Vec3{x + 0.5, y, z - 0.7 + 0.0005}, 1.4, 0.455, false},
		{"boat north 0.002 in", mgl32.Vec3{x + 0.5, y, z - 0.7 + 0.002}, 1.4, 0.455, true},
		{"boat south 0.002 in", mgl32.Vec3{x + 0.5, y, z + 1.7 - 0.002}, 1.4, 0.455, true},
		{"player feet 0.29 up", mid.Add(mgl32.Vec3{0, 0.29, 0}), 0.6, 1.8, true},
		{"player feet 0.31 up", mid.Add(mgl32.Vec3{0, 0.31, 0}), 0.6, 1.8, false},
		{"player feet 0.375 up", mid.Add(mgl32.Vec3{0, 0.375, 0}), 0.6, 1.8, false},
		{"player feet 1.04 up", mid.Add(mgl32.Vec3{0, 1.04, 0}), 0.6, 1.8, false},
		{"player head 0.04 under", mid.Sub(mgl32.Vec3{0, 1.8 + 0.04, 0}), 0.6, 1.8, false},
		{"player head 0.0005 in", mid.Sub(mgl32.Vec3{0, 1.8 - 0.0005, 0}), 0.6, 1.8, false},
		{"player head 0.002 in", mid.Sub(mgl32.Vec3{0, 1.8 - 0.002, 0}), 0.6, 1.8, true},
	} {
		lo, hi := standingBox(c.feet, c.w, c.h)
		var end bool
		onRegion(d, func(r *world.Region) { _, end = p.s.portalsAt(r, lo, hi) })
		if end != c.touch {
			t.Errorf("%s: in the end portal %v, want %v", c.name, end, c.touch)
		}
	}
}

// TestProjectilePortalsByData reads from the entity data which projectiles a portal takes, as
// BDS 1.26.70 decides it: every one without minecraft:dimension_bound. Measured there: an arrow
// stays on an end portal, a thrown splash potion goes through.
func TestProjectilePortalsByData(t *testing.T) {
	t.Parallel()
	p, _ := meleeScene(t)
	for id, bound := range map[string]bool{nameArrow: true, entityname.ThrownTrident: true, nameSplashPotion: false, nameSnowball: false} {
		spec, ok := p.s.projectileSpec(id, "")
		if !ok {
			t.Fatalf("no projectile %s", id)
		}
		if spec.DimensionBound != bound {
			t.Errorf("%s: dimension bound %v, want %v", id, spec.DimensionBound, bound)
		}
	}
}
