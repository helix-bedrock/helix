package sim

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
)

// TestConsoleEntities checks that the console finds the entities of every region of the
// overworld and changes them at once, as a running BDS does, whose console sees all that is
// loaded.
func TestConsoleEntities(t *testing.T) {
	t.Parallel()
	runCommandCasesOn(t, []commandCase{{"gamerule domobspawning false", ""}, {"tp @s 0 -60 0", ""}, {"kill @e[type=!player]", ""}}, func(w *World) {
		far := w.Host.Overworld().KeepLoaded(world.Radius(4000, 4000, 40), true)
		t.Cleanup(far.Release)
		eventually(t, "the far chunk", func() bool { return console(w, "testforblock 4000 -64 4000 air") != `-testforblock.outOfWorld` })
		for _, c := range []commandCase{
			{"gamerule domobspawning false", `+gamerule.success ["domobspawning" "false"]`},
			{"kill @e[type=!player]", ""},
			{"summon armor_stand 9000 -60 9000", `-summon.failed`},
			{"testfor @e[type=!player]", `-generic.noTargetMatch`},
			{"summon armor_stand 4000 -60 4000", `+summon.success`},
			{"summon armor_stand 4002 -60 4000", `+summon.success`},
			{"testfor @e[type=armor_stand]", `+testfor.success ["armor_stand, armor_stand"]`},
			{"tp @e[x=4002,y=-60,z=4000,r=1] 4 -60 4", `+tp.success.coordinates ["armor_stand" "4.50" "-60.00" "4.50"]`},
			{"execute as @e[x=4000,y=-60,z=4000,r=1] at @s run setblock ~ ~3 ~ stone", `+setblock.success`},
			{"testforblock 4000 -57 4000 stone", `+testforblock.success ["4000" "-57" "4000"]`},
			{"tag @e[type=armor_stand] add a", ""},
			{"testfor @e[tag=a]", `+testfor.success ["armor_stand, armor_stand"]`},
			{"execute as @a run testfor @s", `+testfor.success ["Probe"]`},
			{"execute in nether run testfor @e[type=armor_stand]", `+testfor.success ["armor_stand, armor_stand"]`},
			{"execute in nether run testfor @e[r=9999]", `-generic.noTargetMatch`},
			{"gamemode survival Probe", ""},
			{"damage Probe 1", `+damage.success ["Probe"]`},
			{"kill @e[type=armor_stand]", `+kill.successful ["armor_stand, armor_stand"]`},
			{"testfor @e[type=armor_stand]", `-generic.noTargetMatch`},
		} {
			if got := console(w, c.line); c.want != "" && got != c.want {
				t.Errorf("%s = %s, want %s", c.line, got, c.want)
			}
		}
	})
}
