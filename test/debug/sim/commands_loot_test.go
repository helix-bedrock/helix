package sim_test

import (
	"testing"

	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
)

// TestLootCommand checks /loot's targets, sources, tools and refusals against the answers of a
// running BDS (item and entity names as Helix writes them).
func TestLootCommand(t *testing.T) {
	t.Parallel()
	const one, none = `+loot.success ["1"]`, `+loot.success ["0"]`
	const outside = `-generic.outOfWorld`
	const table = `"chests/simple_dungeon"`
	replaced := func(slot, id string) string {
		return `+loot.replaceSuccess ["` + slot + `" "` + id + `" "Probe" "1" "1"]`
	}
	runCommandCases(t, []commandCase{
		{"gamerule domobspawning false", ""},
		{"tp @s 0 -60 0", ""},
		{"kill @e[type=!player]", ""},
		{"loot spawn 2 -60 2 mine 0 -61 0", one},
		{"loot spawn 2 -60 2 mine 0 -50 0", none},
		{"loot spawn 2 -60 2 mine 0 -300 0", none},
		{"loot spawn 2 -60 2 mine 5000 -61 0", outside},
		{"loot spawn 5000 -60 2 mine 0 -61 0", outside},
		{"testfor @e[type=item]", `+testfor.success ["Dirt"]`},
		{"loot spawn 2 -60 2 kill @e[type=item]", `-loot.failure.entityNoLootTable ["item"]`},
		{"setblock 4 -60 3 stone", ""},
		{"loot spawn 2 -60 2 mine 4 -60 3", none},
		{"loot spawn 2 -60 2 mine 4 -60 3 wooden_pickaxe", one},
		{"loot spawn 2 -60 2 mine 4 -60 3 stick", none},
		{"loot spawn 2 -60 2 mine 4 -60 3 nosuch", none},
		{"clear @s", ""},
		{"replaceitem entity @s slot.weapon.mainhand 0 diamond_pickaxe", ""},
		{"loot give @s mine 4 -60 3 mainhand", one},
		{"loot give @s mine 4 -60 3 offhand", none},
		{"loot spawn 2 -60 2 loot " + table, ""},
		{`loot spawn 2 -60 2 loot "CHESTS/simple_dungeon"`, ""},
		{`loot spawn 2 -60 2 loot "nosuch"`, `-loot.failure.invalidLootTable ["loot_tables/nosuch.json"]`},
		{`loot give nobody loot "nosuch"`, `-loot.failure.invalidLootTable ["loot_tables/nosuch.json"]`},
		{"loot give nobody loot " + table, `-generic.noTargetMatch`},
		{"loot give @e mine 0 -61 0", `-generic.targetNotPlayer`},
		{"summon armor_stand 6 -60 6", ""},
		{"loot spawn 2 -60 2 kill @e[type=armor_stand]", none},
		{"loot spawn 2 -60 2 kill @e", `-generic.tooManyTargets`},
		{"loot give @s kill @s", none},
		{"loot give @s kill @e[tag=nobody]", `-generic.noTargetMatch`},
		{"setblock 3 -60 3 chest", ""},
		{"loot insert 3 -60 3 mine 0 -61 0", one},
		{"loot insert 3 -60 3 mine 3 -60 3", one},
		{"loot insert 3 -61 3 loot " + table, `-loot.failure.noContainer ["Pos(3,-61,3)"]`},
		{"loot insert 5000 -60 3 mine 0 -61 0", outside},
		{"loot replace block 3 -60 3 slot.container 0 mine 0 -61 0", `+loot.replaceSuccess.block ["slot.container" "0" "1" "1"]`},
		{"loot replace block 3 -60 3 slot.container 27 mine 0 -61 0", `-loot.failure.invalidSlotIdForSlotType ["27" "0" "26" "none"]`},
		{"loot replace block 3 -60 3 slot.container 20 8 mine 0 -61 0", `-loot.failure.countExceedsContainerSize ["27"]`},
		{"loot replace block 3 -60 3 slot.container 0 0 mine 0 -61 0", none},
		{"loot replace block 3 -60 3 slot.container 0 -1 mine 0 -61 0", `-loot.failure.negativeCount`},
		{"loot replace entity @s slot.hotbar 8 mine 0 -61 0", replaced("slot.hotbar", "8")},
		{"loot replace entity @s slot.hotbar 9 mine 0 -61 0", `-loot.failure.invalidSlotIdForSlotType ["9" "0" "8" "slot.hotbar"]`},
		{"loot replace entity @s slot.inventory 26 mine 0 -61 0", replaced("slot.inventory", "26")},
		{"loot replace entity @s slot.enderchest 0 mine 0 -61 0", replaced("slot.enderchest", "0")},
		{"loot replace entity @s slot.enderchest 24 9 loot " + table, `-loot.failure.countExceedsContainerSize ["27"]`},
		{"loot replace entity @s slot.armor.head 5 mine 0 -61 0", replaced("slot.armor.head", "5")},
		{"loot replace entity @s slot.armor.chest 0 mine 0 -61 0", `+loot.replaceSuccess ["slot.armor.chest" "0" "Probe" "0" "0"]`},
		{"loot replace entity @s slot.armor 0 mine 0 -61 0", `-loot.failure.invalidSlotTypeForEntity ["Probe" "slot.armor"]`},
		{"loot replace entity @s slot.equippable 0 mine 0 -61 0", `-generic.exception`},
		{"loot replace entity @s slot.hotbar 0 mine 0 -50 0", none},
		{"loot replace entity @e[type=armor_stand] slot.hotbar 0 mine 0 -61 0", `-loot.failure.invalidSlotTypeForEntity ["Armor Stand" "slot.hotbar"]`},
		{"loot replace entity @e[type=armor_stand] slot.weapon.mainhand 3 mine 0 -61 0", `+loot.replaceSuccess ["slot.weapon.mainhand" "3" "Armor Stand" "1" "1"]`},
	})
}

// TestLootKillOtherRegion rolls the loot of a mob on another region and hands it over here.
func TestLootKillOtherRegion(t *testing.T) {
	t.Parallel()
	runCommandCasesOn(t, []commandCase{
		{"gamerule domobspawning false", ""}, {"tp @s 0 -60 0", ""}, {"clear @s", ""},
		{"testfor @e[type=iron_golem]", until + `+testfor.success ["Iron Golem"]`},
		{"loot give @s kill @e[type=iron_golem]", silent},
		{"testfor @s[hasitem={item=iron_ingot}]", until + `+testfor.success ["Probe"]`},
	}, func(w *sim.World) {
		far := w.Host.Overworld().KeepLoaded(world.Radius(4000, 4000, 40), true)
		t.Cleanup(far.Release)
		eventually(t, "the far golem", func() bool { return console(w, "summon iron_golem 4000 -60 4000") == `+summon.success` })
	})
}
