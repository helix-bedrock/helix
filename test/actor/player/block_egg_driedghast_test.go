package player_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestDriedGhastHatches: in water a dried ghast rehydrates a stage a tick and the tick at
// stage 3 hatches a ghastling and removes the block; out of water it dries back.
func TestDriedGhastHatches(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Stone, nil)
	w.HostIn.SetUpMobs()
	pos := cube.Pos{10, y + 1, 5}
	blocks := w.Blocks
	level := func(r *world.Region) int32 {
		b, _ := r.Block(pos, 0)
		if blocks.Name(b) != blockname.DriedGhast {
			return -1
		}
		v, _ := blocks.States(b)[statename.RehydrationLevel].(int32)
		return v
	}
	tick := func(r *world.Region) {
		b, _ := r.Block(pos, 0)
		w.Host.TickDriedGhast(r, pos, b)
	}
	w.Run(func(r *world.Region) {
		w.Set(t, r, pos, blockname.DriedGhast, nil)
		tick(r)
		if got := level(r); got != 0 {
			t.Errorf("dry at 0: level %d, want 0", got)
		}
		water, _ := blocks.Block(blockname.Water)
		r.SetBlock(pos, 1, water)
		for want := int32(1); want <= 3; want++ {
			tick(r)
			if got := level(r); got != want {
				t.Fatalf("in water: level %d, want %d", got, want)
			}
		}
		r.SetBlock(pos, 1, blocks.Air())
		tick(r)
		if got := level(r); got != 2 {
			t.Fatalf("dried: level %d, want 2", got)
		}
		r.SetBlock(pos, 1, water)
		tick(r)
		tick(r)
		if got := level(r); got != -1 {
			t.Fatalf("after hatching the block is still there at level %d", got)
		}
	})
	var babies int
	var list []*world.Entity
	w.WaitTicks(t, 5)
	w.Run(func(r *world.Region) {
		for _, e := range r.AppendEntities(list[:0]) {
			if m, ok := e.Owner().(*player.Mob); ok && m.Type() == entityname.HappyGhast {
				if playertest.Mob(m).Brain.Flag(behavior.FlagBaby) {
					babies++
				}
			}
		}
	})
	if babies != 1 {
		t.Fatalf("%d ghastlings hatched, want 1", babies)
	}
}
