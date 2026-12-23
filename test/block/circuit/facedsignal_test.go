package circuit_test

import (
	"strings"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// signalMaker makes a block entity that gives a set signal for every shelf and copper golem statue.
type signalMaker struct{ blocks *registry.Blocks }

func (m signalMaker) Load(cube.Pos, map[string]any) (world.BlockEntity, bool) { return nil, false }

func (m signalMaker) New(block uint32) world.BlockEntity {
	name := m.blocks.Name(block)
	if strings.HasSuffix(name, "_shelf") || strings.HasSuffix(name, "_golem_statue") {
		return &setSignal{}
	}
	return nil
}

// setSignal gives the comparator signal it was set to.
type setSignal struct{ signal int32 }

func (s *setSignal) SaveData(cube.Pos) map[string]any               { return map[string]any{} }
func (s *setSignal) NetworkData(cube.Pos) map[string]any            { return map[string]any{} }
func (s *setSignal) ComparatorSignal(*world.Region, cube.Pos) int32 { return s.signal }

// TestComparatorReadsFaced checks a comparator reads a shelf only from behind, a copper golem statue from every side,
// and follows what they hold without the block changing.
func TestComparatorReadsFaced(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	w.d.SetBlockEntities(w.circuits.Entities(signalMaker{w.reg.Blocks}))
	at, read := cube.Pos{1, surfaceY, 3}, cube.Pos{1, surfaceY, 2}
	comp := w.state(t, blockname.UnpoweredComparator, map[string]any{statename.CardinalDirection: "north"})
	w.run(func(r *world.Region) { place(r, at, comp) })
	for _, c := range []struct {
		name, facing string
		reads        bool
	}{
		{blockname.OakShelf, "north", true}, {blockname.OakShelf, "south", false}, {blockname.OakShelf, "east", false},
		{blockname.CopperGolemStatue, "north", true}, {blockname.CopperGolemStatue, "south", true},
	} {
		block := w.state(t, c.name, map[string]any{statename.CardinalDirection: c.facing})
		w.run(func(r *world.Region) { place(r, read, block) })
		for _, signal := range []int32{5, 2} {
			w.run(func(r *world.Region) {
				be, _ := r.BlockEntity(read)
				if s, ok := be.(*setSignal); ok {
					s.signal = signal
				} else {
					t.Errorf("%s has %T", c.name, be)
				}
			})
			w.pass(8)
			want := signal
			if !c.reads {
				want = 0
			}
			w.run(func(r *world.Region) {
				be, _ := r.BlockEntity(at)
				if be == nil {
					t.Error("no comparator")
				} else if got := be.SaveData(at)["OutputSignal"]; got != want {
					t.Errorf("%s facing %s holding %d: the comparator reads %v, want %d", c.name, c.facing, signal, got, want)
				}
			})
		}
	}
}
