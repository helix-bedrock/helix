package world

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/world/cube"
)

// orderEntity records where it was when it ticked, and removes another block entity
// the first time it ticks, if told to.
type orderEntity struct {
	// log is the shared list of positions in the order they ticked.
	log *[]cube.Pos
	// remove is a position whose block entity this one takes away when it ticks.
	remove *cube.Pos
	// add is a block entity this one adds at addAt when it ticks.
	add   *orderEntity
	addAt cube.Pos
	// chunk is the chunk it lives in.
	chunk *Chunk
}

// SaveData is unused here.
func (*orderEntity) SaveData(cube.Pos) map[string]any { return nil }

// NetworkData is unused here.
func (*orderEntity) NetworkData(cube.Pos) map[string]any { return nil }

// TickBlockEntity logs the tick and makes its change once.
func (e *orderEntity) TickBlockEntity(_ *Region, pos cube.Pos) {
	*e.log = append(*e.log, pos)
	if e.remove != nil {
		e.chunk.removeBlockEntity(*e.remove)
		e.remove = nil
	}
	if e.add != nil {
		e.add.chunk = e.chunk
		e.chunk.addBlockEntity(e.addAt, e.add)
		e.add = nil
	}
}

// TestBlockEntityTickOrderShuffled checks that a chunk's block entities tick once each
// per tick in an order drawn anew each tick, as BDS's shuffle does, and that one removed
// mid-loop is skipped and one added mid-loop waits for the next tick.
func TestBlockEntityTickOrderShuffled(t *testing.T) {
	var log []cube.Pos
	c := &Chunk{blockEntities: map[cube.Pos]BlockEntity{}}
	r := &Region{}
	const n = 8
	for i := range n {
		c.addBlockEntity(cube.Pos{i, 0, 0}, &orderEntity{log: &log, chunk: c})
	}
	orders := map[string]bool{}
	for range 20 {
		log = log[:0]
		r.tickBlockEntities(c)
		if len(log) != n {
			t.Fatalf("ticked %d block entities, want %d", len(log), n)
		}
		sorted := slices.SortedFunc(slices.Values(log), func(a, b cube.Pos) int { return a[0] - b[0] })
		for i, p := range sorted {
			if p[0] != i {
				t.Fatalf("tick order %v does not tick each once", log)
			}
		}
		key := ""
		for _, p := range log {
			key += string(rune('0' + p[0]))
		}
		orders[key] = true
	}
	if len(orders) < 10 {
		t.Fatalf("only %d different orders in 20 ticks, want a fresh shuffle each tick", len(orders))
	}

	// Every block entity removes another and adds a new one: the removed ones that had not
	// ticked yet are skipped, the added ones tick only next time.
	log = log[:0]
	victim, added := cube.Pos{0, 0, 0}, cube.Pos{100, 0, 0}
	for p, be := range c.blockEntities {
		if p != victim {
			o := be.(*orderEntity)
			v := victim
			o.remove, o.add, o.addAt = &v, &orderEntity{log: &log}, added
		}
	}
	r.tickBlockEntities(c)
	if slices.Contains(log, added) {
		t.Fatalf("a block entity added during the loop ticked the same tick: %v", log)
	}
	if len(log) != n && len(log) != n-1 {
		t.Fatalf("ticked %d, want %d or %d", len(log), n, n-1)
	}
	log = log[:0]
	r.tickBlockEntities(c)
	if !slices.Contains(log, added) || slices.Contains(log, victim) {
		t.Fatalf("next tick %v: want the added one and not the removed one", log)
	}
}
