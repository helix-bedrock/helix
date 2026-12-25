package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob/guardian"
	"github.com/helix-bedrock/helix/world"
)

// TestGuardianSpikes hits a guardian lying still: the mob that hit it takes its spikes. A
// projectile's hit takes none.
func TestGuardianSpikes(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	var o, by *Mob
	onRegion(d, func(*world.Region) {
		var ok, ok2 bool
		o, ok = p.s.SpawnMobEvent(d, entityname.Guardian, mgl32.Vec3{8.5, float32(y + 1), 8.5}, 0, "")
		by, ok2 = p.s.SpawnMobEvent(d, "minecraft:iron_golem", mgl32.Vec3{10.5, float32(y + 1), 8.5}, 0, "")
		if !ok || !ok2 {
			t.Fatal("no guardian or golem")
		}
	})
	var before, shot, after float32
	onRegion(d, func(*world.Region) {
		id := by.m.ID()
		// It has ticked by now, and may have started to swim.
		o.m.SetFlag(guardian.FlagMoving, false)
		before = by.Health()
		o.hurtBy(1, id, causeProjectile)
		shot = by.Health()
		o.hurtBy(1, id, 2)
		after = by.Health()
	})
	if shot != before {
		t.Fatalf("a projectile's hit cost %v", before-shot)
	}
	if after != before-guardian.SpikeDamage {
		t.Fatalf("health %v after hitting a guardian, was %v", after, before)
	}
}
