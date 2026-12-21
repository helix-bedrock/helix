package world

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/world/cube"
)

// fakeLink is a chain link that acts on the states in acts (layer 0 only), records each
// NeighbourChanged it gets in calls, and hands every call on.
type fakeLink struct {
	BlockTicker
	// id is the link's number in calls.
	id int
	// acts are the states the link acts on.
	acts map[uint32]bool
	// calls is the shared log of links that got NeighbourChanged.
	calls *[]int
}

// Next is the next link.
func (f *fakeLink) Next() BlockTicker { return f.BlockTicker }

// PassesNeighbour reports whether the link does not act on block.
func (f *fakeLink) PassesNeighbour(block uint32, layer uint8) bool {
	return layer != 0 || !f.acts[block]
}

// NeighbourChanged logs the call when the link acts, then hands it on.
func (f *fakeLink) NeighbourChanged(r *Region, pos, from cube.Pos, block uint32, layer uint8) {
	if f.calls != nil && layer == 0 && f.acts[block] {
		*f.calls = append(*f.calls, f.id)
	}
	if f.BlockTicker != nil {
		f.BlockTicker.NeighbourChanged(r, pos, from, block, layer)
	}
}

// fakeChain builds n links; link i acts on state i and on state 100.
func fakeChain(n int, calls *[]int) BlockTicker {
	var next BlockTicker
	for i := n - 1; i >= 0; i-- {
		next = &fakeLink{BlockTicker: next, id: i, acts: map[uint32]bool{uint32(i): true, 100: true}, calls: calls} //nolint:gosec // small test numbers
	}
	return next
}

// TestNeighbourDispatchSameCalls checks the dispatch runs the same links in the same order
// as walking the chain, for every state and layer.
func TestNeighbourDispatchSameCalls(t *testing.T) {
	var walked, jumped []int
	walk := fakeChain(16, &walked)
	d := NewNeighbourDispatch(fakeChain(16, &jumped), 101)
	for layer := range uint8(3) {
		for block := range uint32(120) {
			walked, jumped = walked[:0], jumped[:0]
			walk.NeighbourChanged(nil, cube.Pos{}, cube.Pos{}, block, layer)
			d.NeighbourChanged(nil, cube.Pos{}, cube.Pos{}, block, layer)
			if !slices.Equal(walked, jumped) {
				t.Fatalf("block %d layer %d: walk %v, dispatch %v", block, layer, walked, jumped)
			}
		}
	}
}

// BenchmarkNeighbourChain is a neighbour change of a state no link acts on, walking 16
// links and through the dispatch.
func BenchmarkNeighbourChain(b *testing.B) {
	walk := fakeChain(16, nil)
	d := NewNeighbourDispatch(fakeChain(16, nil), 101)
	b.Run("walk", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			walk.NeighbourChanged(nil, cube.Pos{}, cube.Pos{}, 50, 0)
		}
	})
	b.Run("dispatch", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			d.NeighbourChanged(nil, cube.Pos{}, cube.Pos{}, 50, 0)
		}
	})
}
