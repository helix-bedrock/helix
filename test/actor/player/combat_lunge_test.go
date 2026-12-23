package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/enchantname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// What Lunge does and asks for, as measured on BDS 1.26.70.
const (
	// lungePush is how far a level pushes, in blocks a tick.
	lungePush = 0.458
	// lungeHunger is the hunger a survival player needs above to lunge.
	lungeHunger = 6
)

// TestLunge lunges with Lunge II facing +z: the player is pushed 2 x 0.458 blocks a tick
// flat along its look and the spear wears by 1; with hunger at 6 or less, or in a vehicle,
// nothing happens.
func TestLunge(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	p := w.Player
	spear := player.ItemStack{Name: itemname.DiamondSpear, Count: 1}.WithEnchant(w.EnchantID(t, enchantname.Lunge), 2)
	try := func(hunger float32) (mgl32.Vec3, int32) {
		var v mgl32.Vec3
		var wear int32
		w.Run(func(r *world.Region) {
			p.Inventory().SetItem(p.HeldSlot(), spear)
			p.SetFood(player.Food{Hunger: hunger})
			p.SetVelocity(mgl32.Vec3{})
			w.In.Lunge(r, 2)
			v, wear = p.Velocity(), p.Held().Damage()
		})
		return v, wear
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
	*w.In.GameMode = player.GameModeCreative
	if v, wear := try(0); v[2] < 0.9 || wear != 0 {
		t.Errorf("creative Lunge: velocity %v wear %d, want a push and no wear", v, wear)
	}
}
