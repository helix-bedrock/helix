package player

import "testing"

// TestSmallFireballSetsFire reads the small fireball's fire rules: it burns, its hit sets its
// target alight, and it lights fire that counts as griefing.
func TestSmallFireballSetsFire(t *testing.T) {
	t.Parallel()
	p, _ := machineWorld(t)
	s, ok := p.s.projectileSpec("minecraft:small_fireball", "")
	if !ok {
		t.Fatal("no small fireball")
	}
	if !s.CatchFire || !s.FireGriefing || !s.ImpactFire || !burningProjectiles[s.ID] {
		t.Fatalf("small fireball fire rules: %+v", s)
	}
	if snow, ok := p.s.projectileSpec(nameSnowball, ""); ok && (snow.CatchFire || snow.ImpactFire) {
		t.Fatal("a snowball sets fire")
	}
}
