package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/world"
)

// TestBlazeFallsSlowly drops a blaze from high up: it never picks up the speed a plain mob
// falls at, whether it has a target or not.
func TestBlazeFallsSlowly(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	var o *Mob
	onRegion(d, func(r *world.Region) {
		var ok bool
		if o, ok = p.s.SpawnMobEvent(d, "minecraft:blaze", mgl32.Vec3{8.5, float32(y + 30), 8.5}, 0, ""); !ok {
			t.Fatal("no blaze")
		}
	})
	var ticks int
	var worst float32
	waitRegion(t, d, func(*world.Region) bool {
		if o.m.OnGround() {
			return true
		}
		if v := o.m.Velocity().Y; v < worst {
			worst = v
		}
		ticks++
		return ticks > 60
	})
	// A plain mob passes 0.4 a tick within six ticks of falling.
	if worst < -0.4 {
		t.Fatalf("blaze falls at %v a tick", worst)
	}
}
