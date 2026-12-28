package blockuse_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/internal/servertest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
)

// TestThingsLightOre drops things on redstone ore and checks which light it, as measured on BDS
// 1.26.70: whatever comes to rest on it, but nothing that only breaks on it or floats.
func TestThingsLightOre(t *testing.T) {
	s, stop := servertest.Run(t, servertest.Config(t))
	defer stop()
	defer s.Host().Overworld().KeepLoaded(world.Radius(0, 0, 48), true).Release()
	run := func(format string, args ...any) bool {
		return s.RunCommandAndWait(fmt.Sprintf(format, args...)).Messages()[0].Success
	}
	within := func(fn func() bool) bool {
		for end := time.Now().Add(testwait.Limit); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if fn() {
				return true
			}
		}
		return false
	}
	servertest.WaitSquare(t, s.Host().Overworld(), 3)
	if !run("fill 0 99 6 36 99 10 %s", blockname.RedstoneOre) {
		t.Fatal("the ore was not placed")
	}
	run("gamerule randomtickspeed 0")
	lit := func(x int) bool { return run("testforblock %d 99 8 %s", x, blockname.LitRedstoneOre) }
	// No egg here: a chicken that hatches from it lights the ore.
	dark := []string{entityname.Snowball, entityname.XpOrb, entityname.EnderCrystal}
	for i, name := range dark {
		if x := i*3 + 1; !run("summon %s %d.5 101 8.5", name, x) {
			t.Errorf("%s was not summoned", name)
		}
	}
	bright := []string{entityname.ArmorStand, entityname.Arrow, entityname.Boat, entityname.Minecart, entityname.Tnt, entityname.Pig}
	for i, name := range bright {
		x := (len(dark)+i)*3 + 1
		if !run("summon %s %d.5 101 8.5", name, x) {
			t.Errorf("%s was not summoned", name)
		}
		if !within(func() bool { return lit(x) }) {
			t.Errorf("%s did not light the ore", name)
		}
	}
	x := (len(dark)+len(bright))*3 + 1
	run("setblock %d 102 8 %s", x, blockname.Sand)
	if !within(func() bool { return lit(x) }) {
		t.Error("falling sand did not light the ore")
	}
	for i, name := range dark {
		if lit(i*3 + 1) {
			t.Errorf("%s lit the ore", name)
		}
	}
}
