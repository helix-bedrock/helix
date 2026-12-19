package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
)

// floatingBoatDefinitions is a new boat's saved group stack: it floats and can be ridden.
var floatingBoatDefinitions = []any{"+" + entityname.Boat, "+" + boatGroupRideDefault}

// TestBoatLandsOnCart drops a boat on a minecart on dry ground: both are stackable, so
// the boat stops on the cart's top and stays there.
func TestBoatLandsOnCart(t *testing.T) {
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	floor := float32(y) + 1
	cart := p.s.SpawnMinecart(d, nameMinecart, mgl32.Vec3{10.5, floor + cartOffset, 5.5})
	boat := loadSavedBoat(t, p, d, mgl32.Vec3{10.5, floor + 3, 5.5}, map[string]any{boatKeyDefinitions: floatingBoatDefinitions})
	waitRegion(t, d, func(*world.Region) bool { return cart.onGround && boat.entity.OnGround() })
	onRegion(d, func(*world.Region) {
		bottom := boat.entity.Position()[1] - boatHeightOffset
		if want := floor + cartHeight; bottom < want-0.01 || bottom > want+0.01 {
			t.Errorf("boat bottom at %v, want the cart's top %v", bottom, want)
		}
	})
}

// TestCartLandsOnBoat drops a minecart on a boat, and a boat on that boat: each lands on
// the one below.
func TestCartLandsOnBoat(t *testing.T) {
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	floor := float32(y) + 1
	low := loadSavedBoat(t, p, d, mgl32.Vec3{10.5, floor, 5.5}, map[string]any{boatKeyDefinitions: floatingBoatDefinitions})
	cart := p.s.SpawnMinecart(d, nameMinecart, mgl32.Vec3{10.5, floor + 3, 5.5})
	other := loadSavedBoat(t, p, d, mgl32.Vec3{12.5, floor, 5.5}, map[string]any{boatKeyDefinitions: floatingBoatDefinitions})
	high := loadSavedBoat(t, p, d, mgl32.Vec3{12.5, floor + 3, 5.5}, map[string]any{boatKeyDefinitions: floatingBoatDefinitions})
	waitRegion(t, d, func(*world.Region) bool { return cart.onGround && high.entity.OnGround() })
	onRegion(d, func(*world.Region) {
		bottom := cart.entity.Position()[1] - cartOffset
		if want := low.entity.Position()[1] - boatHeightOffset + boatHeight; bottom < want-0.01 || bottom > want+0.01 {
			t.Errorf("cart bottom at %v, want the boat's top %v", bottom, want)
		}
		bottom = high.entity.Position()[1] - boatHeightOffset
		if want := other.entity.Position()[1] - boatHeightOffset + boatHeight; bottom < want-0.01 || bottom > want+0.01 {
			t.Errorf("upper boat bottom at %v, want the lower boat's top %v", bottom, want)
		}
	})
}
