package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix/actor/player"
)

// A speed ability reads from the highest layer that sets it; flags are not speeds.
func TestAbilitySpeed(t *testing.T) {
	a := player.DefaultAbilities()
	if a.Speed(player.AbilityFlySpeed) != 0.05 || a.Speed(player.AbilityWalkSpeed) != 0.1 {
		t.Fatalf("defaults: fly %v walk %v", a.Speed(player.AbilityFlySpeed), a.Speed(player.AbilityWalkSpeed))
	}
	a.SetSpeed(player.AbilityLayerSpectator, player.AbilityFlySpeed, 0.3)
	if a.Speed(player.AbilityFlySpeed) != 0.3 {
		t.Errorf("spectator layer fly speed %v, want 0.3", a.Speed(player.AbilityFlySpeed))
	}
	a.Unset(player.AbilityLayerSpectator)
	if a.Speed(player.AbilityFlySpeed) != 0.05 || a.Speed(player.AbilityMayFly) != 0 {
		t.Errorf("after unset: fly %v, flag as speed %v", a.Speed(player.AbilityFlySpeed), a.Speed(player.AbilityMayFly))
	}
}
