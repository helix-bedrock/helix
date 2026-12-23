package player

import (
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// BlockGrowEvent is a plant about to grow, on a random tick or from bone meal: a crop's,
// stem's, nether wart's, cocoa pod's, sweet berry bush's or pitcher crop's next stage, a
// stem's melon or pumpkin, sugar cane, cactus and its flower, bamboo, kelp, a chorus flower
// growing or dying, weeping, twisting and cave vines, and big dripleaves. What bone meal
// scatters around (grass and flowers, seagrass, coral, sea pickles) fires only a
// BlockFertilizeEvent. Cancel it to keep the blocks as they are.
type BlockGrowEvent struct {
	Cancellable
	Region *world.Region
	// Pos is the block that grows: the plant itself, or the block a plant grows into (the air
	// above sugar cane, the side a stem's fruit grows on). From is the plant it grows from,
	// Pos itself for a plant that grows in place.
	Pos, From cube.Pos
	// Block is the state Pos is to get.
	Block uint32
}

// OnBlockGrow listens to plants growing.
func OnBlockGrow(s *Setup, fn func(e *BlockGrowEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.blockGrowEv, fn, p, opts...)
}

// BlockSpreadEvent is a block about to spread onto another: a grass block onto dirt, or a
// vine onto the blocks around it. Cancel it to keep the block as it is.
type BlockSpreadEvent struct {
	Cancellable
	Region *world.Region
	// Pos is the block spread onto and From the block spreading. A vine taking hold of
	// another side where it is has Pos and From the same.
	Pos, From cube.Pos
	// Block is the state Pos is to get.
	Block uint32
}

// OnBlockSpread listens to blocks spreading.
func OnBlockSpread(s *Setup, fn func(e *BlockSpreadEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.blockSpreadEv, fn, p, opts...)
}

// BlockFadeEvent is a block about to waste away on its own: a grass block smothered by
// what is above it turning to dirt, and farmland turning to dirt (dried out with nothing
// growing on it, under a solid block, or trampled). Cancel it to keep the block as it is.
type BlockFadeEvent struct {
	Cancellable
	Region *world.Region
	Pos    cube.Pos
	// Block is the state the block is to turn into.
	Block uint32
}

// OnBlockFade listens to blocks wasting away.
func OnBlockFade(s *Setup, fn func(e *BlockFadeEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.blockFadeEv, fn, p, opts...)
}

// MoistureChangeEvent is farmland about to get wetter, wet through by water near it or rain,
// or drier, a step at a time. Cancel it to keep the moisture as it is.
type MoistureChangeEvent struct {
	Cancellable
	Region *world.Region
	Pos    cube.Pos
	// Block is the farmland state it is to get, and Moisture that state's moisture: 0 dry to
	// 7 wet.
	Block    uint32
	Moisture int
}

// OnMoistureChange listens to farmland getting wetter or drier.
func OnMoistureChange(s *Setup, fn func(e *MoistureChangeEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.moistureEv, fn, p, opts...)
}

// StructureGrowEvent is a sapling about to grow into a tree, on its own or from bone meal.
// Cancel it to keep the sapling; set Feature to grow another feature in its place.
type StructureGrowEvent struct {
	Cancellable
	Region *world.Region
	// Pos is the sapling, the lowest corner of a 2x2 when Square: a tree grown from four.
	Pos    cube.Pos
	Square bool
	// Sapling is the sapling's block.
	Sapling uint32
	// Feature is the tree feature to place, as "minecraft:birch_tree_feature". A feature the
	// world does not know grows nothing, and the saplings stay.
	Feature string
}

// OnStructureGrow listens to saplings growing into trees.
func OnStructureGrow(s *Setup, fn func(e *StructureGrowEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.structureGrowEv, fn, p, opts...)
}

// BlockFertilizeEvent is bone meal about to be used on a block that takes it, by a player
// or a dispenser (Player nil). Cancel it and nothing grows and no bone meal is used. The
// growth it brings fires its own events after it: BlockGrowEvent, StructureGrowEvent.
type BlockFertilizeEvent struct {
	Cancellable
	Player *Player
	Region *world.Region
	Pos    cube.Pos
	// Block is the block the bone meal is used on.
	Block uint32
}

// OnBlockFertilize listens to bone meal used on blocks.
func OnBlockFertilize(s *Setup, fn func(e *BlockFertilizeEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.fertilizeEv, fn, p, opts...)
}

// hookBlockChanges asks the plugins about the changes farming and fire make on their own.
func (s *Host) hookBlockChanges() {
	if s.farm != nil {
		s.farm.SetGuard(s.farmGuard)
		s.farm.SetPots(s.tickPot)
	}
	if s.fire != nil {
		s.fire.SetGuard(s.fireGuard)
	}
	if s.liquids != nil {
		s.liquids.SetGuard(s.liquidGuard)
	}
}

// farmGuard fires the event for a change farming is about to make: false if a listener
// refused it. Runs: owner of the region.
func (s *Host) farmGuard(r *world.Region, c *farm.Change) bool {
	g := s.game
	if g == nil {
		return true
	}
	switch c.Kind {
	case farm.Grow:
		if g.blockGrowEv.Has() {
			e := BlockGrowEvent{Region: r, Pos: c.Pos, From: c.From, Block: c.Block}
			g.blockGrowEv.fire(&e)
			return !e.Cancelled()
		}
	case farm.Spread:
		if g.blockSpreadEv.Has() {
			e := BlockSpreadEvent{Region: r, Pos: c.Pos, From: c.From, Block: c.Block}
			g.blockSpreadEv.fire(&e)
			return !e.Cancelled()
		}
	case farm.Fade:
		if g.blockFadeEv.Has() {
			e := BlockFadeEvent{Region: r, Pos: c.Pos, Block: c.Block}
			g.blockFadeEv.fire(&e)
			return !e.Cancelled()
		}
	case farm.Moisture:
		if g.moistureEv.Has() {
			m, _ := s.reg.Blocks.States(c.Block)[statename.MoisturizedAmount].(int32)
			e := MoistureChangeEvent{Region: r, Pos: c.Pos, Block: c.Block, Moisture: int(m)}
			g.moistureEv.fire(&e)
			return !e.Cancelled()
		}
	case farm.Tree:
		if g.structureGrowEv.Has() {
			e := StructureGrowEvent{Region: r, Pos: c.Pos, Square: c.Square, Sapling: c.Block, Feature: c.Feature}
			g.structureGrowEv.fire(&e)
			c.Feature = e.Feature
			return !e.Cancelled()
		}
	}
	return true
}

// fertilizeAllowed fires the BlockFertilizeEvent for bone meal on the block at pos, which
// takes it: false if a listener refused it. p is nil for a dispenser. Runs: owner of the
// region.
func (s *Host) fertilizeAllowed(r *world.Region, p *Player, pos cube.Pos) bool {
	if s.game == nil || !s.game.fertilizeEv.Has() {
		return true
	}
	b, ok := r.Block(pos, 0)
	if !ok || s.farm == nil || !s.farm.TakesBoneMeal(b) {
		return true
	}
	e := BlockFertilizeEvent{Player: p, Region: r, Pos: pos, Block: b}
	s.game.fertilizeEv.fire(&e)
	return !e.Cancelled()
}
