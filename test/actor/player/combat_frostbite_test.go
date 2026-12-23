package player_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// savedGroups are the component groups a mob's save lists.
func savedGroups(o *player.Mob) []string {
	saved, ok := playertest.Mob(o).Save()
	if !ok {
		return nil
	}
	var out []string
	if defs, ok := saved.Data[player.KeyDefinitions].([]any); ok {
		for _, d := range defs {
			out = append(out, fmt.Sprint(d))
		}
	}
	return out
}

// TestZombieInPowderSnowStartsFrostbite checks the zombie's frostbite conversion filters: a
// zombie in powder snow (any block its box covers) starts turning, one wearing leather
// armour (minecraft:leather_tier) does not.
func TestZombieInPowderSnowStartsFrostbite(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	w.HostIn.SetUpMobs()
	w.Run(func(r *world.Region) {
		for _, x := range []int{4, 12} {
			for dy := 1; dy <= 3; dy++ {
				w.Set(t, r, cube.Pos{x, y + dy, 10}, blockname.PowderSnow, nil)
			}
		}
	})
	bare, ok := w.Host.SpawnMobEvent(w.Dim, entityname.Zombie, mgl32.Vec3{4.5, float32(y) + 1, 10.5}, 0, "minecraft:as_adult")
	if !ok {
		t.Fatal("no zombie definition")
	}
	dressed, _ := w.Host.SpawnMobEvent(w.Dim, entityname.Zombie, mgl32.Vec3{12.5, float32(y) + 1, 10.5}, 0, "minecraft:as_adult")
	w.Wait(t, func(*world.Region) bool { return bare.Entity() != nil && dressed.Entity() != nil })
	w.Run(func(*world.Region) {
		playertest.Mob(dressed).Brain.SetEquipment(mob.EquipHead, behavior.Item{Name: itemname.LeatherHelmet, Count: 1})
	})
	const turning = "+minecraft:start_frostbite_transformation"
	w.Wait(t, func(*world.Region) bool { return slices.Contains(savedGroups(bare), turning) })
	// A second later, as the sensors run every tick, the bare one is still turning and the
	// dressed one never started.
	w.WaitTicks(t, 20)
	var bareGroups, dressedGroups []string
	w.Run(func(*world.Region) { bareGroups, dressedGroups = savedGroups(bare), savedGroups(dressed) })
	if !slices.Contains(bareGroups, turning) {
		t.Fatalf("a zombie in powder snow stopped turning: %v", bareGroups)
	}
	if slices.Contains(dressedGroups, turning) {
		t.Fatalf("a zombie in a leather helmet started turning: %v", dressedGroups)
	}
}

// TestRangedFrostbiteHoldsIceBall spawns a ranged frostbite: its equipment table puts an ice
// ball in its main hand, and its AddActor carries the frostbite's aux value.
func TestRangedFrostbiteHoldsIceBall(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	w.HostIn.SetUpMobs()
	var err error
	if *w.HostIn.EntityLoot, err = loot.NewEntityTables(); err != nil {
		t.Fatal(err)
	}
	o, ok := w.Host.SpawnMobEvent(w.Dim, entityname.Frostbite, mgl32.Vec3{8.5, float32(y) + 1, 8.5}, 0, "minecraft:as_ranged_adult")
	if !ok {
		t.Fatal("no frostbite definition")
	}
	w.Wait(t, func(*world.Region) bool {
		return o.Entity() != nil && playertest.Mob(o).Brain.Equipment(mob.EquipMainhand).Name == itemname.IceBall
	})
	w.Run(func(*world.Region) {
		if v, _ := playertest.Mob(o).Metadata()[protocol.EntityDataKeyAuxValueData].(int16); v != 5 {
			t.Errorf("aux value %v, want 5", playertest.Mob(o).Metadata()[protocol.EntityDataKeyAuxValueData])
		}
	})
}

// TestRangedFrostbiteSpawnOrder checks BDS's order for a fresh ranged frostbite: its spawn event
// runs before its equipment table is rolled, so switch_to_ranged (which needs the ice ball in
// hand) fails and it starts in neither ranged nor melee mode, holding the ice ball, with the
// mode switcher to pick a mode once it has a target.
func TestRangedFrostbiteSpawnOrder(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	w.HostIn.SetUpMobs()
	var err error
	if *w.HostIn.EntityLoot, err = loot.NewEntityTables(); err != nil {
		t.Fatal(err)
	}
	o, ok := w.Host.SpawnMobEvent(w.Dim, entityname.Frostbite, mgl32.Vec3{8.5, float32(y) + 1, 8.5}, 0, "minecraft:as_ranged_adult")
	if !ok {
		t.Fatal("no frostbite definition")
	}
	w.Wait(t, func(*world.Region) bool {
		return o.Entity() != nil && playertest.Mob(o).Brain.Equipment(mob.EquipMainhand).Name == itemname.IceBall
	})
	w.Run(func(*world.Region) {
		groups := savedGroups(o)
		for _, g := range []string{"minecraft:ranged_mode", "minecraft:melee_mode"} {
			for _, s := range groups {
				if s == "+"+g {
					t.Errorf("fresh ranged frostbite has %s: %v", g, groups)
				}
			}
		}
		if !slices.Contains(groups, "+minecraft:mode_switcher") {
			t.Errorf("no mode switcher: %v", groups)
		}
	})
}
