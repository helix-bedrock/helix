package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/world"
)

// TestLunge lunges with Lunge II facing +z: the player is pushed 2 x 0.458 blocks a tick
// flat along its look and the spear wears by 1; with hunger at 6 or less, or in a vehicle,
// nothing happens.
func TestLunge(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	spear := ItemStack{Name: itemname.DiamondSpear, Count: 1}.WithEnchant(enchantLunge, 2)
	try := func(hunger float32) (mgl32.Vec3, int32) {
		p.inventory.main[p.inventory.held] = spear
		var v mgl32.Vec3
		runIn(t, d, func(r *world.Region) {
			p.attributes.set(attrHunger, hunger)
			p.move.velocity = mgl32.Vec3{}
			p.lunge(r, 2)
			v = p.move.velocity
		})
		return v, p.inventory.Held().Damage()
	}
	v, wear := try(20)
	if want := float32(2 * lungePush); v[2] < want-0.001 || v[2] > want+0.001 || v[0] != 0 || v[1] != 0 || wear != 1 {
		t.Errorf("Lunge II: velocity %v wear %d, want z %v wear 1", v, wear, want)
	}
	if v, wear := try(lungeHunger); v != (mgl32.Vec3{}) || wear != 0 {
		t.Errorf("Lunge at hunger 6: velocity %v wear %d, want none", v, wear)
	}
	if v, _ := try(lungeHunger + 1); v[2] < 0.9 {
		t.Errorf("Lunge at hunger 7: velocity %v, want a push", v)
	}
	p.gameMode = GameModeCreative
	if v, wear := try(0); v[2] < 0.9 || wear != 0 {
		t.Errorf("creative Lunge: velocity %v wear %d, want a push and no wear", v, wear)
	}
}
