package player

import "testing"

// TestFlyingClearsFall checks BDS's reset of the fall distance while the player flies: a flight
// down must not hurt on landing, while may-fly alone keeps the distance.
func TestFlyingClearsFall(t *testing.T) {
	p := testPlayer(t)
	m := &MoveInfo{}
	p.abilities.SetFlag(AbilityLayerBase, AbilityMayFly, true)
	if p.fallCleared(m, -1) {
		t.Fatal("may-fly alone cleared the fall")
	}
	p.abilities.SetFlag(AbilityLayerBase, AbilityFlying, true)
	if !p.fallCleared(m, -1) {
		t.Fatal("flying kept the fall")
	}
}
