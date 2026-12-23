package test

import (
	"fmt"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
)

// TestThingsLightOre drops things on redstone ore and checks which light it, as measured on BDS
// 1.26.70: whatever comes to rest on it, but nothing that only breaks on it or floats.
func TestThingsLightOre(t *testing.T) {
	s, stop := runServer(t, testConfig(t))
	defer stop()
	defer s.Host().Overworld().KeepLoaded(world.Radius(0, 0, 48), true).Release()
	run := func(format string, args ...any) bool {
		return s.RunCommandAndWait(fmt.Sprintf(format, args...)).Messages()[0].Success
	}
	within := func(fn func() bool) bool {
		for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if fn() {
				return true
			}
		}
		return false
	}
	if !within(func() bool { return run("fill -2 99 -2 34 99 2 %s", blockname.RedstoneOre) }) {
		t.Fatal("the ground never came")
	}
	run("gamerule randomtickspeed 0")
	lit := func(x int) bool { return run("testforblock %d 99 0 %s", x, blockname.LitRedstoneOre) }
	// No egg here: a chicken that hatches from it lights the ore.
	dark := []string{entityname.Snowball, entityname.XpOrb, entityname.EnderCrystal}
	for i, name := range dark {
		if x := i * 3; !run("summon %s %d.5 101 0.5", name, x) {
			t.Errorf("%s was not summoned", name)
		}
	}
	bright := []string{entityname.ArmorStand, entityname.Arrow, entityname.Boat, entityname.Minecart, entityname.Tnt, entityname.Pig}
	for i, name := range bright {
		x := (len(dark) + i) * 3
		if !run("summon %s %d.5 101 0.5", name, x) {
			t.Errorf("%s was not summoned", name)
		}
		if !within(func() bool { return lit(x) }) {
			t.Errorf("%s did not light the ore", name)
		}
	}
	x := (len(dark) + len(bright)) * 3
	run("setblock %d 102 0 %s", x, blockname.Sand)
	if !within(func() bool { return lit(x) }) {
		t.Error("falling sand did not light the ore")
	}
	for i, name := range dark {
		if lit(i * 3) {
			t.Errorf("%s lit the ore", name)
		}
	}
}
