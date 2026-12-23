package player

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
)

// TestEntityTargetEffects gives, reads, removes and clears effects on a cow picked as a
// selector target, as /effect does on a mob.
func TestEntityTargetEffects(t *testing.T) {
	t.Parallel()
	p, d := apiWorldOf(t, func(*Setup) {}, true)
	p.flush = func() {} // no client to flush to
	p.s.setUpMobs()
	var cow *Mob
	runIn(t, d, func(r *world.Region) {
		var ok bool
		if cow, ok = p.s.newMob(entityname.Cow, mgl32.Vec3{5, 0, 5}, 0, definition.InitSpawned, "minecraft:entity_born"); !ok {
			t.Error("no cow")
			return
		}
		if !cow.spawn(r, SpawnCommand) {
			t.Error("cow not spawned")
		}
	})
	if cow == nil {
		t.Fatal("no cow")
	}
	for end := time.Now().Add(time.Minute); cow.entity.Region() == nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the cow never reached a region")
		}
	}
	runIn(t, d, func(*world.Region) {
		target := EntityTarget{e: cow.entity}
		if !target.IsMob() {
			t.Fatal("a cow is not a mob")
		}
		target.GiveEffect(ActiveEffect{ID: EffectSpeed, Amplifier: 2, Duration: 200})
		if amp, ok := target.Effect(EffectSpeed); !ok || amp != 2 {
			t.Errorf("speed after give: %d %v", amp, ok)
		}
		target.GiveEffect(ActiveEffect{ID: EffectWeakness, Duration: 200})
		target.RemoveEffect(EffectSpeed)
		if _, ok := target.Effect(EffectSpeed); ok {
			t.Error("speed still active after remove")
		}
		target.ClearEffects()
		if n := len(target.Effects()); n != 0 {
			t.Errorf("%d effects after clear", n)
		}
	})
}
