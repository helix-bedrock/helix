package sim_test

import (
	"strings"
	"testing"

	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// TestConsoleEntities checks that the console finds the entities of every region of the
// overworld and changes them at once, as a running BDS does, whose console sees all that is
// loaded.
func TestConsoleEntities(t *testing.T) {
	t.Parallel()
	runCommandCasesOn(t, []commandCase{{"gamerule domobspawning false", ""}, {"tp @s 0 -60 0", ""}, {"kill @e[type=!player]", ""}}, func(w *sim.World) {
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
			{"testfor @e[type=armor_stand]", `+testfor.success ["Armor Stand, Armor Stand"]`},
			{"tp @e[x=4002,y=-60,z=4000,r=1] 4 -60 4", `+tp.success.coordinates ["Armor Stand" "4.50" "-60.00" "4.50"]`},
			{"execute as @e[x=4000,y=-60,z=4000,r=1] at @s run setblock ~ ~3 ~ stone", `+setblock.success`},
			{"testforblock 4000 -57 4000 stone", `+testforblock.success ["4000" "-57" "4000"]`},
			{"tag @e[type=armor_stand] add a", ""},
			{"testfor @e[tag=a]", `+testfor.success ["Armor Stand, Armor Stand"]`},
			{"execute as @a run testfor @s", `+testfor.success ["Probe"]`},
			{"execute in nether run testfor @e[type=armor_stand]", `+testfor.success ["Armor Stand, Armor Stand"]`},
			{"execute in nether run testfor @e[r=9999]", `-generic.noTargetMatch | -execute.failed ["testfor" "Server"]`},
			{"gamemode survival Probe", ""},
			{"damage Probe 1", `+damage.success ["Probe"]`},
			{"kill @e[type=armor_stand]", `+kill.successful ["Armor Stand, Armor Stand"]`},
			{"testfor @e[type=armor_stand]", `-generic.noTargetMatch`},
		} {
			if got := console(w, c.line); c.want != "" && got != c.want {
				t.Errorf("%s = %s, want %s", c.line, got, c.want)
			}
		}
	})
}

// TestCommandAreaTicked checks a command finds a chunk that is loaded but not ticked out of
// the world, as BDS grants a command area only over chunks ticked this tick or the last, and
// finds it once a ticking hold ticks it.
func TestCommandAreaTicked(t *testing.T) {
	t.Parallel()
	runCommandCasesOn(t, []commandCase{{"tp @s 0 -60 0", ""}}, func(w *sim.World) {
		d := w.Host.Overworld()
		pos := mcdb.ChunkPos{6000 >> 4, 6000 >> 4}
		frozen := d.KeepLoaded(world.Chunks(pos), false)
		t.Cleanup(frozen.Release)
		eventually(t, "the unticked chunk to load", func() bool {
			done := make(chan bool, 1)
			if !d.RunIfLoaded(pos, func(r *world.Region) { done <- r.ChunkLoaded(pos) }) {
				return false
			}
			return <-done
		})
		for _, line := range []string{"testforblock 6000 -64 6000 air", "setblock 6000 -60 6000 stone", "execute if block 6000 -64 6000 air"} {
			if got := console(w, line); got == "" || got[0] != '-' {
				t.Errorf("%s in a loaded, unticked chunk = %q, want out of the world", line, got)
			}
		}
		ticking := d.KeepLoaded(world.Chunks(pos), true)
		t.Cleanup(ticking.Release)
		eventually(t, "the chunk to tick", func() bool { return console(w, "testforblock 6000 -64 6000 air") != `-testforblock.outOfWorld` })
		if got := console(w, "setblock 6000 -60 6000 stone"); got != `+setblock.success` {
			t.Errorf("setblock in a ticked chunk = %s", got)
		}
	})
}

// TestTickingAreaCommand checks /tickingarea keeps an area loaded and ticked with nobody
// near, so commands work there, keeps the limits, and lets it go when removed.
func TestTickingAreaCommand(t *testing.T) {
	t.Parallel()
	runCommandCasesOn(t, []commandCase{{"tp @s 0 -60 0", ""}}, func(w *sim.World) {
		far := "testforblock 8000 -64 8000 air"
		if got := console(w, far); got != `-testforblock.outOfWorld` {
			t.Fatalf("before the area: %s", got)
		}
		for _, c := range []struct{ line, prefix string }{
			{"tickingarea add 7990 0 7990 8010 0 8010 farm", "+tickingarea-add-bounds.success"},
			{"tickingarea add 7990 0 7990 8010 0 8010 FARM", "-tickingarea-add.conflictingname"},
			{"tickingarea add 0 0 0 200 0 200", "-tickingarea-add.chunkfailure"},
			{"tickingarea add circle 0 0 0 5", "-tickingarea-add.radiusfailure"},
			{"tickingarea add circle 0 0 0 -1", "-generic.radiusNegative"},
			{"tickingarea list", "+§a%commands.tickingarea-list.success.currentDimension"},
		} {
			if got := console(w, c.line); !strings.HasPrefix(got, c.prefix) {
				t.Errorf("%s = %s, want %s...", c.line, got, c.prefix)
			}
		}
		eventually(t, "the area to tick", func() bool { return console(w, far) != `-testforblock.outOfWorld` })
		if n := w.Host.TickingAreas().Len(); n != 1 {
			t.Fatalf("%d areas", n)
		}
		if got := console(w, "tickingarea remove farm"); !strings.HasPrefix(got, "+tickingarea-remove.success") {
			t.Errorf("remove = %s", got)
		}
		eventually(t, "the area to go", func() bool { return console(w, far) == `-testforblock.outOfWorld` })
		if got := console(w, "tickingarea remove_all"); !strings.HasPrefix(got, "-") {
			t.Errorf("remove_all with none = %s", got)
		}
	})
}
