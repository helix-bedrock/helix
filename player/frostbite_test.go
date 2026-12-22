package player

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// savedGroups are the component groups a mob's save lists.
func savedGroups(o *Mob) []string {
	saved, ok := o.saveEntity(o.entity)
	if !ok {
		return nil
	}
	var out []string
	if defs, ok := saved.Data["definitions"].([]any); ok {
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
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	onRegion(d, func(r *world.Region) {
		for _, x := range []int{4, 12} {
			for dy := 1; dy <= 3; dy++ {
				setNamed(t, p, r, cube.Pos{x, y + dy, 10}, blockname.PowderSnow, nil)
			}
		}
	})
	bare, ok := p.s.SpawnMobEvent(d, "minecraft:zombie", mgl32.Vec3{4.5, float32(y) + 1, 10.5}, 0, "minecraft:as_adult")
	if !ok {
		t.Skip("no zombie definition")
	}
	dressed, _ := p.s.SpawnMobEvent(d, "minecraft:zombie", mgl32.Vec3{12.5, float32(y) + 1, 10.5}, 0, "minecraft:as_adult")
	waitRegion(t, d, func(*world.Region) bool { return bare.entity != nil && dressed.entity != nil })
	onRegion(d, func(*world.Region) {
		dressed.m.SetEquipment(mob.EquipHead, behavior.Item{Name: "minecraft:leather_helmet", Count: 1})
	})
	const turning = "+minecraft:start_frostbite_transformation"
	waitRegion(t, d, func(*world.Region) bool { return slices.Contains(savedGroups(bare), turning) })
	// A second later, as the sensors run every tick, the bare one is still turning and the
	// dressed one never started.
	until := time.Now().Add(time.Second)
	waitRegion(t, d, func(*world.Region) bool { return time.Now().After(until) })
	var bareGroups, dressedGroups []string
	onRegion(d, func(*world.Region) { bareGroups, dressedGroups = savedGroups(bare), savedGroups(dressed) })
	if !slices.Contains(bareGroups, turning) {
		t.Fatalf("a zombie in powder snow stopped turning: %v", bareGroups)
	}
	if slices.Contains(dressedGroups, turning) {
		t.Fatalf("a zombie in a leather helmet started turning: %v", dressedGroups)
	}
}

// TestZombieAux checks the zombie class's aux value actor data.
func TestZombieAux(t *testing.T) {
	for typ, want := range map[string]int16{
		"minecraft:zombie": 0, "minecraft:husk": 2, "minecraft:drowned": 4, "minecraft:frostbite": 5,
		"minecraft:zombie_pigman": 0,
	} {
		if got, ok := mob.ZombieAux(typ); !ok || got != want {
			t.Errorf("%s: %d %v, want %d", typ, got, ok, want)
		}
	}
	if _, ok := mob.ZombieAux("minecraft:skeleton"); ok {
		t.Error("a skeleton has the zombie aux value")
	}
}

// TestRangedFrostbiteHoldsIceBall spawns a ranged frostbite: its equipment table puts an ice
// ball in its main hand, and its AddActor carries the frostbite's aux value.
func TestRangedFrostbiteHoldsIceBall(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	var err error
	if p.s.entityLoot, err = loot.NewEntityTables(); err != nil {
		t.Fatal(err)
	}
	o, ok := p.s.SpawnMobEvent(d, "minecraft:frostbite", mgl32.Vec3{8.5, float32(y) + 1, 8.5}, 0, "minecraft:as_ranged_adult")
	if !ok {
		t.Skip("no frostbite definition")
	}
	waitRegion(t, d, func(*world.Region) bool {
		return o.entity != nil && o.m.Equipment(mob.EquipMainhand).Name == nameIceBall
	})
	onRegion(d, func(*world.Region) {
		if v, _ := o.metadata()[protocol.EntityDataKeyAuxValueData].(int16); v != 5 {
			t.Errorf("aux value %v, want 5", o.metadata()[protocol.EntityDataKeyAuxValueData])
		}
	})
}

// TestRangedFrostbiteSpawnOrder checks BDS's order for a fresh ranged frostbite: its spawn event
// runs before its equipment table is rolled, so switch_to_ranged (which needs the ice ball in
// hand) fails and it starts in neither ranged nor melee mode, holding the ice ball, with the
// mode switcher to pick a mode once it has a target.
func TestRangedFrostbiteSpawnOrder(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	var err error
	if p.s.entityLoot, err = loot.NewEntityTables(); err != nil {
		t.Fatal(err)
	}
	o, ok := p.s.SpawnMobEvent(d, "minecraft:frostbite", mgl32.Vec3{8.5, float32(y) + 1, 8.5}, 0, "minecraft:as_ranged_adult")
	if !ok {
		t.Skip("no frostbite definition")
	}
	waitRegion(t, d, func(*world.Region) bool {
		return o.entity != nil && o.m.Equipment(mob.EquipMainhand).Name == nameIceBall
	})
	onRegion(d, func(*world.Region) {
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
