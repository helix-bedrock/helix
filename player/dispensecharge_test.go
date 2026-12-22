package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
)

// The dispenser of a shotScene, facing east, and the block in front of it.
var (
	shotFrom  = cube.Pos{3, chargeFloor + 1, 8}
	shotFront = shotFrom.Side(cube.FaceEast)
)

// shotScene is a chargeScene with a dispenser that holds a stack of item.
func shotScene(t *testing.T, item string) (*Player, *world.Dimension) {
	t.Helper()
	p, d := chargeScene(t, func(*Setup) {})
	d.SetBlockEntities(chestEntities{s: p.s})
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, shotFrom, blockname.Dispenser, map[string]any{statename.FacingDirection: int32(cube.FaceEast)})
		p.s.chestAt(r, shotFrom).Inventory(r).SetItem(0, ItemStack{Name: item, Count: 64})
	})
	return p, d
}

// shoot fires the dispenser once and gives the projectile it shot, nil for none.
func shoot(t *testing.T, p *Player, d *world.Dimension) *Projectile {
	t.Helper()
	var shot *Projectile
	seen := map[*Projectile]bool{}
	flying := func(r *world.Region, fn func(o *Projectile)) {
		for _, e := range r.AppendEntities(nil) {
			if o, ok := e.Owner().(*Projectile); ok {
				fn(o)
			}
		}
	}
	runIn(t, d, func(r *world.Region) {
		flying(r, func(o *Projectile) { seen[o] = true })
		b, _ := r.Block(shotFrom, 0)
		p.s.Dispense(r, shotFrom, b)
	})
	n := 0
	waitRegion(t, d, func(r *world.Region) bool {
		flying(r, func(o *Projectile) {
			if !seen[o] {
				shot = o
			}
		})
		n++
		return shot != nil || n > 5
	})
	return shot
}

// TestDispensedProjectileStart is where BDS 1.26.70 starts a projectile shot sideways: 0.7 in
// front of the dispenser's middle and 0.3 above its bottom.
func TestDispensedProjectileStart(t *testing.T) {
	t.Parallel()
	for _, item := range []string{itemname.Arrow, itemname.Snowball} {
		p, d := shotScene(t, item)
		shot := shoot(t, p, d)
		if shot == nil {
			t.Fatalf("%s not shot", item)
		}
		if want := (mgl32.Vec3{4.2, chargeFloor + 1.3, 8.5}); shot.start.Sub(want).Len() > 1e-4 {
			t.Errorf("%s starts at %v, want %v", item, shot.start, want)
		}
	}
}
