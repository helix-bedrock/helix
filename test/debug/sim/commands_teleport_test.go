package sim_test

import "testing"

// TestTeleportEntities checks /tp with entities to move and to go to, as a running BDS
// answered (entity names as Helix writes them).
func TestTeleportEntities(t *testing.T) {
	t.Parallel()
	runCommandCases(t, []commandCase{
		{"gamerule domobspawning false", ""},
		{"tp @s 0 100 0", ""},
		{"kill @e[type=!player]", ""},
		{"summon armor_stand 3 -60 3", ""},
		{"tag @e[type=armor_stand] add a", ""},
		{"tp @e[type=armor_stand] 4 -60 4", `+tp.success.coordinates ["Armor Stand" "4.50" "-60.00" "4.50"]`},
		{"testfor @e[x=4,y=-60,z=4,r=1]", `+testfor.success ["Armor Stand"]`},
		{"tp @s @e[type=armor_stand]", `+tp.success ["Probe" "Armor Stand"]`},
		{"tp @e @e", `-generic.tooManyTargets`},
		{"tp @s 0 -60 0 facing @e[type=armor_stand]", `+tp.success.coordinates ["Probe" "0.50" "-60.00" "0.50"]`},
		{"tp @e[type=armor_stand] @s", `+tp.success ["Armor Stand" "Probe"]`},
		{"execute as @e[type=armor_stand] at @s run tp ~2 ~ ~", `+tp.success.coordinates ["Armor Stand" "2.50" "-60.00" "0.50"]`},
		{"tp @e[tag=nobody] 0 0 0", `-generic.noTargetMatch`},
		// It leaves on the next tick of its region.
		{"tp @e[type=armor_stand] 5000 -60 5000", `+tp.success.coordinates ["Armor Stand" "5000.50" "-60.00" "5000.50"]`},
		{"list", ""},
		{"testfor @e[type=armor_stand]", until + `-generic.noTargetMatch`},
		{"tp @s 5000 -60 5000", ""},
		{"list", ""}, {"list", ""}, {"list", ""}, {"list", ""}, {"list", ""}, {"list", ""},
		{"testfor @e[type=armor_stand,tag=a]", `+testfor.success ["Armor Stand"]`},
		{"execute in nether run tp @e[type=armor_stand] 0 100 0", `+tp.success.coordinates ["Armor Stand" "0.50" "100.00" "0.50"]`},
		{"list", ""},
		{"testfor @e[type=armor_stand]", until + `-generic.noTargetMatch`},
		// It arrives once the chunk there is made.
		{"execute in nether run tp @s 0 100 0", ""},
		{"testfor @e[type=armor_stand,tag=a]", until + `+testfor.success ["Armor Stand"]`},
	})
}
