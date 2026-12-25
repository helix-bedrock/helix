package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestGolemStatue puts a copper golem into a statue and lets it out again: the golem goes
// when the statue takes it, and one comes back when the statue is released.
func TestGolemStatue(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	blocks := p.s.reg.Blocks
	statue, ok := blocks.Block("minecraft:oxidized_copper_golem_statue")
	if !ok {
		t.Fatal("no statue block")
	}
	at := cube.Pos{8, y + 1, 8}
	var o *Mob
	onRegion(d, func(r *world.Region) {
		r.SetBlock(at, 0, statue)
		o, ok = p.s.SpawnMobEvent(d, entityname.CopperGolem, mgl32.Vec3{10.5, float32(y + 1), 8.5}, 0, "minecraft:from_player_default")
	})
	if !ok {
		t.Fatal("no copper golem")
	}
	n := 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 5 })
	var fail string
	onRegion(d, func(r *world.Region) {
		if p.s.golemStatueAt(r, at) == nil {
			fail = "the statue has no block entity"
			return
		}
		p.s.serializeGolem(r, at, o.m)
		if g := p.s.golemStatueAt(r, at); g.state.Actor == nil {
			fail = "the statue did not take the golem"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
	// The golem goes with minecraft:instant_despawn, which waits for the chunks around it;
	// this world has one chunk, so the component is what shows it is on its way out.
	var leaving bool
	onRegion(d, func(*world.Region) { leaving = o.gone || o.m.HasGoal(o.m.ID(), "minecraft:instant_despawn") })
	if !leaving {
		t.Fatal("the golem stayed after it became a statue")
	}
	onRegion(d, func(*world.Region) {
		if !o.gone {
			o.entity.Remove()
			o.gone = true
		}
	})
	golems := func(r *world.Region) (count int) {
		for _, e := range r.AppendEntities(nil) {
			if m, ok := e.Owner().(*Mob); ok && !m.gone && m.m.Type() == entityname.CopperGolem {
				count++
			}
		}
		return count
	}
	onRegion(d, func(r *world.Region) {
		b, _ := r.Block(at, 0)
		if !p.s.releaseGolem(r, at, b) {
			fail = "the statue did not let the golem out"
			return
		}
		if b, _ := r.Block(at, 0); b != blocks.Air() {
			fail = "the statue block stayed"
		}
	})
	if fail != "" {
		t.Fatal(fail)
	}
	n, count := 0, 0
	waitRegion(t, d, func(r *world.Region) bool { n++; count = golems(r); return count == 1 || n > 40 })
	if count != 1 {
		t.Fatalf("%d golems after the statue was released", count)
	}
}
