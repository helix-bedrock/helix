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

// TestRunEntityEvent runs /event's per-target step: a cow runs an event of its file, an event
// its file lacks and an empty name fail, and a player fails with its type.
func TestRunEntityEvent(t *testing.T) {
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
		if typ, ok := RunEntityEvent(target, "minecraft:ageable_grow_up"); !ok || typ != entityname.Cow {
			t.Errorf("grow up: %q %v", typ, ok)
		}
		if typ, ok := RunEntityEvent(target, "minecraft:no_such_event"); ok || typ != entityname.Cow {
			t.Errorf("unknown event: %q %v", typ, ok)
		}
		if _, ok := RunEntityEvent(target, ""); ok {
			t.Error("an empty event ran")
		}
		if typ, ok := RunEntityEvent(p, "minecraft:ageable_grow_up"); ok || typ != entityname.Player {
			t.Errorf("player: %q %v", typ, ok)
		}
		// The player's own file has BDS's raid omen events.
		if typ, ok := RunEntityEvent(p, "minecraft:gain_raid_omen"); !ok || typ != entityname.Player {
			t.Errorf("player raid omen event: %q %v", typ, ok)
		}
	})
}
