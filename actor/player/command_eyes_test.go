package player

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
)

// TestTargetEyeHeight anchors a command at a cow's eyes: they are the cow's own eye height
// (nine tenths of its box height), not its feet.
func TestTargetEyeHeight(t *testing.T) {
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
	for end := time.Now().Add(testwait.Limit); cow.entity.Region() == nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the cow never reached a region")
		}
	}
	runIn(t, d, func(*world.Region) {
		target := EntityTarget{e: cow.entity}
		target.ensureReady()
		b := cow.m.Box()
		if got, want := TargetEyeHeight(target), 0.9*(b.Max.Y-b.Min.Y); got == 0 || !near(got, want) {
			t.Errorf("cow eye height %v, want %v", got, want)
		}
	})
}
