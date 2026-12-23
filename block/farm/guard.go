package farm

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// ChangeKind says what a change farming makes on its own is.
type ChangeKind uint8

const (
	// Grow is a plant growing, on a random tick or from bone meal: a crop's, stem's, nether
	// wart's, cocoa pod's, sweet berry bush's or pitcher crop's next stage, a stem's melon or
	// pumpkin, sugar cane, cactus and its flower, bamboo, kelp, chorus flowers, weeping,
	// twisting and cave vines, and big dripleaves. What bone meal scatters around (grass and
	// flowers, seagrass, coral, sea pickles) is not asked about.
	Grow ChangeKind = iota
	// Spread is a block spreading onto another: a grass block onto dirt, or a vine onto the
	// blocks around it.
	Spread
	// Fade is a block wasting away: a grass block left in the dark or under a block turning
	// to dirt, and farmland turning to dirt (dried out with nothing on it, under a solid
	// block, or trampled), and leaves decaying, where Block is air.
	Fade
	// Moisture is farmland getting wetter or drier.
	Moisture
	// Tree is a sapling growing into a tree.
	Tree
)

// Change is one block change farming is about to make on its own.
type Change struct {
	Kind ChangeKind
	// Pos is the block that changes and Block the state it is to get. For a Tree, Pos is the
	// sapling (the lowest corner of a 2x2 of them) and Block the sapling.
	Pos   cube.Pos
	Block uint32
	// From is the block a change comes from: the plant that grows into Pos or the block that
	// spreads onto it. It is Pos for a block that changes in place.
	From cube.Pos
	// Feature is the feature a Tree places, as "minecraft:birch_tree_feature"; the guard may
	// change it to grow another. Square is whether the tree grows from a 2x2 of saplings.
	Feature string
	Square  bool
}

// GuardFunc says whether farming may make change c: false keeps the blocks as they are. Runs:
// owner of the region, before the change.
type GuardFunc func(r *world.Region, c *Change) bool

// SetGuard sets what allows or refuses the changes farming makes on its own; nil allows them
// all. Runs: any goroutine.
func (t *Ticker) SetGuard(f GuardFunc) {
	if f == nil {
		t.guard.Store(nil)
		return
	}
	t.guard.Store(&f)
}

// allowed asks the guard whether c may happen.
func (t *Ticker) allowed(r *world.Region, c *Change) bool {
	g := t.guard.Load()
	return g == nil || (*g)(r, c)
}

// change makes the block at pos block, a change of kind from the block at from, when the
// guard allows it. True if it did.
func (t *Ticker) change(r *world.Region, kind ChangeKind, from, pos cube.Pos, block uint32) bool {
	if !t.allowed(r, &Change{Kind: kind, Pos: pos, Block: block, From: from}) {
		return false
	}
	t.set(r, pos, block)
	return true
}

// mayGrow asks the guard about the plant at from growing block at pos without making the
// change, for growth that sets more blocks than one.
func (t *Ticker) mayGrow(r *world.Region, from, pos cube.Pos, block uint32) bool {
	return t.allowed(r, &Change{Kind: Grow, Pos: pos, Block: block, From: from})
}

// TakesBoneMeal reports whether bone meal does anything on block: Fertilizable's blocks, and
// the sea floor it grows seagrass and coral on.
func (t *Ticker) TakesBoneMeal(block uint32) bool {
	_, floor := t.seabedKit.floors[block]
	return floor || t.Fertilizable(block)
}
