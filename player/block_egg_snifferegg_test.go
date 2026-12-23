package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestSnifferEggHatches ticks a sniffer egg three times: it cracks twice, then a baby
// sniffer takes its place.
func TestSnifferEggHatches(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	blocks := p.s.reg.Blocks
	egg, ok := blocks.Block("minecraft:sniffer_egg")
	if !ok {
		t.Skip("no sniffer egg block")
	}
	at := cube.Pos{8, y + 1, 8}
	var fail string
	onRegion(d, func(r *world.Region) {
		r.SetBlock(at, 0, egg)
		for i, want := range []string{"cracked", "max_cracked"} {
			b, _ := r.Block(at, 0)
			p.s.TickSnifferEgg(r, at, b)
			b, _ = r.Block(at, 0)
			if got, _ := blocks.States(b)[statename.CrackedState].(string); got != want {
				fail = "after tick " + string(rune('1'+i)) + " the egg is " + got
				return
			}
		}
		b, _ := r.Block(at, 0)
		p.s.TickSnifferEgg(r, at, b)
		if b, _ = r.Block(at, 0); b != blocks.Air() {
			fail = "the egg is still there after it hatched"
			return
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
	n := 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 3 })
	onRegion(d, func(r *world.Region) {
		for _, e := range r.AppendEntities(nil) {
			if o, isMob := e.Owner().(*Mob); isMob && o.m.Type() == entityname.Sniffer {
				if !o.m.Baby() {
					fail = "the hatched sniffer is not a baby"
				}
				return
			}
		}
		fail = "no sniffer hatched"
	})
	if fail != "" {
		t.Fatal(fail)
	}
}
