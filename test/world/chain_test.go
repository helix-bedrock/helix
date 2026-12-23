package world_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// fakeLink is a chain link that acts on the states in acts (layer 0 only), records each
// NeighbourChanged it gets in calls, and hands every call on.
type fakeLink struct {
	world.BlockTicker
	// id is the link's number in calls.
	id int
	// acts are the states the link acts on.
	acts map[uint32]bool
	// calls is the shared log of links that got NeighbourChanged.
	calls *[]int
}

// Next is the next link.
func (f *fakeLink) Next() world.BlockTicker { return f.BlockTicker }

// PassesNeighbour reports whether the link does not act on block.
func (f *fakeLink) PassesNeighbour(block uint32, layer uint8) bool {
	return layer != 0 || !f.acts[block]
}

// PassesPlaced is PassesNeighbour.
func (f *fakeLink) PassesPlaced(block uint32, layer uint8) bool {
	return f.PassesNeighbour(block, layer)
}

// PassesQueued is PassesNeighbour on layer 0.
func (f *fakeLink) PassesQueued(block uint32) bool { return !f.acts[block] }

// QueuedTick logs the call (id plus 100) when the link acts, then hands it on.
func (f *fakeLink) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
	if f.calls != nil && f.acts[block] {
		*f.calls = append(*f.calls, f.id+100)
	}
	if f.BlockTicker != nil {
		f.BlockTicker.QueuedTick(r, pos, block)
	}
}

// Placed logs the call (negated id) when the link acts, then hands it on.
func (f *fakeLink) Placed(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if f.calls != nil && layer == 0 && f.acts[block] {
		*f.calls = append(*f.calls, -f.id-1)
	}
	if f.BlockTicker != nil {
		f.BlockTicker.Placed(r, pos, block, layer)
	}
}

// NeighbourChanged logs the call when the link acts, then hands it on.
func (f *fakeLink) NeighbourChanged(r *world.Region, pos, from cube.Pos, block uint32, layer uint8) {
	if f.calls != nil && layer == 0 && f.acts[block] {
		*f.calls = append(*f.calls, f.id)
	}
	if f.BlockTicker != nil {
		f.BlockTicker.NeighbourChanged(r, pos, from, block, layer)
	}
}

// fakeChain builds n links; link i acts on state i and on state 100.
func fakeChain(n int, calls *[]int) world.BlockTicker {
	var next world.BlockTicker
	for i := n - 1; i >= 0; i-- {
		next = &fakeLink{BlockTicker: next, id: i, acts: map[uint32]bool{uint32(i): true, 100: true}, calls: calls} //nolint:gosec // small test numbers
	}
	return next
}

// TestChainDispatchSameCalls checks the dispatch runs the same links in the same order
// as walking the chain, for every state and layer.
func TestChainDispatchSameCalls(t *testing.T) {
	var walked, jumped []int
	walk := fakeChain(16, &walked)
	d := world.NewChainDispatch(fakeChain(16, &jumped), 101)
	for layer := range uint8(3) {
		for block := range uint32(120) {
			walked, jumped = walked[:0], jumped[:0]
			walk.NeighbourChanged(nil, cube.Pos{}, cube.Pos{}, block, layer)
			d.NeighbourChanged(nil, cube.Pos{}, cube.Pos{}, block, layer)
			walk.Placed(nil, cube.Pos{}, block, layer)
			d.Placed(nil, cube.Pos{}, block, layer)
			walk.QueuedTick(nil, cube.Pos{}, block)
			d.QueuedTick(nil, cube.Pos{}, block)
			if !slices.Equal(walked, jumped) {
				t.Fatalf("block %d layer %d: walk %v, dispatch %v", block, layer, walked, jumped)
			}
		}
	}
}

// BenchmarkNeighbourChain is a neighbour change, and a placing, of a state no link acts on, walking 16
// links and through the dispatch.
func BenchmarkNeighbourChain(b *testing.B) {
	walk := fakeChain(16, nil)
	d := world.NewChainDispatch(fakeChain(16, nil), 101)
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
	b.Run("placed-walk", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			walk.Placed(nil, cube.Pos{}, 50, 0)
		}
	})
	b.Run("placed-dispatch", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			d.Placed(nil, cube.Pos{}, 50, 0)
		}
	})
	b.Run("queued-walk", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			walk.QueuedTick(nil, cube.Pos{}, 50)
		}
	})
	b.Run("queued-dispatch", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			d.QueuedTick(nil, cube.Pos{}, 50)
		}
	})
}
