package circuit

import (
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Shelves and redstone, from BDS 1.26.60's shelf power handler: a shelf that
// gains power plays activate (538), one that loses it deactivate (539), and powered shelves
// side by side facing the same way join in rows of up to three, kept in
// powered_shelf_type: 0 alone, 1 the row's start, 2 its middle, 3 its end. A row runs from
// its start toward the next side, the cardinal direction one turn on from the shelf's.
// Not ported: BDS's repair of a row whose shelves changed without power changing
const (
	// ShelfAlone is a shelf in no row.
	ShelfAlone = 0
	// ShelfStart is the first shelf of a row.
	ShelfStart = 1
	// ShelfMiddle is the middle shelf of a row of three.
	ShelfMiddle = 2
	// ShelfEnd is the last shelf of a row.
	ShelfEnd = 3
)

// ShelfDirection is the way a shelf faces, south without a state that says so.
func ShelfDirection(states map[string]any) direction.Cardinal {
	name, _ := states[statename.CardinalDirection].(string)
	facing, _ := direction.Parse(name)
	return facing
}

// ShelfSide is the block steps along the row from pos: positive toward the next side (the
// cardinal one turn on from the shelf's), negative toward the previous one.
func ShelfSide(pos cube.Pos, facing direction.Cardinal, steps int) cube.Pos {
	side := facing.Turned(1).Face()
	if steps < 0 {
		side, steps = side.Opposite(), -steps
	}
	for range steps {
		pos = pos.Side(side)
	}
	return pos
}

// shelfJoins matches BDS: the shelf at pos is powered and faces dir.
func (t *Ticker) shelfJoins(c *regionCircuit, pos cube.Pos, dir direction.Cardinal) bool {
	block, ok := c.r.Block(pos, 0)
	if !ok || !blockfamily.Shelf.Has(t.blocks.Name(block)) {
		return false
	}
	states := t.blocks.States(block)
	return bitState(states, statename.PoweredBit) && ShelfDirection(states) == dir
}

// shelfIs matches BDS: the shelf at pos is powered with the row place typ.
func (t *Ticker) shelfIs(c *regionCircuit, pos cube.Pos, typ int32) bool {
	block, ok := c.r.Block(pos, 0)
	if !ok || !blockfamily.Shelf.Has(t.blocks.Name(block)) {
		return false
	}
	states := t.blocks.States(block)
	return bitState(states, statename.PoweredBit) && intState(states, statename.PoweredShelfType) == typ
}

// setShelf matches BDS: the shelf's power bit and row place.
func (t *Ticker) setShelf(c *regionCircuit, pos cube.Pos, powered bool, typ int32) {
	block, ok := c.r.Block(pos, 0)
	if !ok || !blockfamily.Shelf.Has(t.blocks.Name(block)) {
		return
	}
	t.setByCircuit(c, pos, t.With(t.With(block, statename.PoweredBit, flag(powered)), statename.PoweredShelfType, typ))
}

// shelfPower is a shelf's onRedstoneUpdate.
func (t *Ticker) shelfPower(c *regionCircuit, pos cube.Pos, block uint32, on bool) {
	states := t.blocks.States(block)
	powered := bitState(states, statename.PoweredBit)
	dir := ShelfDirection(states)
	switch {
	case on && !powered:
		blockuse.Sound(t.blocks, c.r, pos, packet.SoundEventActivate, block)
		t.linkShelf(c, pos, dir)
	case !on && powered:
		blockuse.Sound(t.blocks, c.r, pos, packet.SoundEventDeactivate, block)
		t.unlinkShelf(c, pos, dir)
	}
}

// linkShelf powers the shelf and joins it to the powered shelves beside it, in BDS's order
// of tries.
func (t *Ticker) linkShelf(c *regionCircuit, pos cube.Pos, dir direction.Cardinal) {
	next, next2 := ShelfSide(pos, dir, 1), ShelfSide(pos, dir, 2)
	prev, prev2 := ShelfSide(pos, dir, -1), ShelfSide(pos, dir, -2)
	if t.shelfJoins(c, next, dir) && t.shelfJoins(c, next2, dir) && t.shelfIs(c, next, ShelfStart) && t.shelfIs(c, next2, ShelfEnd) {
		t.setShelf(c, pos, true, ShelfStart)
		t.setShelf(c, next, true, ShelfMiddle)
		return
	}
	nextAlone := t.shelfJoins(c, next, dir) && t.shelfIs(c, next, ShelfAlone)
	prevAlone := t.shelfJoins(c, prev, dir) && t.shelfIs(c, prev, ShelfAlone)
	switch {
	case nextAlone && prevAlone:
		t.setShelf(c, prev, true, ShelfStart)
		t.setShelf(c, pos, true, ShelfMiddle)
		t.setShelf(c, next, true, ShelfEnd)
	case nextAlone:
		t.setShelf(c, pos, true, ShelfStart)
		t.setShelf(c, next, true, ShelfEnd)
	case t.shelfJoins(c, prev, dir) && t.shelfJoins(c, prev2, dir) && t.shelfIs(c, prev, ShelfEnd) && t.shelfIs(c, prev2, ShelfStart):
		t.setShelf(c, prev, true, ShelfMiddle)
		t.setShelf(c, pos, true, ShelfEnd)
	case prevAlone:
		t.setShelf(c, prev, true, ShelfStart)
		t.setShelf(c, pos, true, ShelfEnd)
	default:
		t.setShelf(c, pos, true, ShelfAlone)
	}
}

// unlinkShelf takes the shelf out of its row and turns it off: the row's rest on each side
// becomes a shorter row or lone shelves.
func (t *Ticker) unlinkShelf(c *regionCircuit, pos cube.Pos, dir direction.Cardinal) {
	next, prev := ShelfSide(pos, dir, 1), ShelfSide(pos, dir, -1)
	if t.shelfJoins(c, next, dir) {
		switch {
		case t.shelfIs(c, next, ShelfEnd):
			t.setShelf(c, next, true, ShelfAlone)
		case t.shelfIs(c, next, ShelfMiddle):
			t.setShelf(c, next, true, ShelfStart)
		}
	}
	if t.shelfJoins(c, prev, dir) {
		switch {
		case t.shelfIs(c, prev, ShelfStart):
			t.setShelf(c, prev, true, ShelfAlone)
		case t.shelfIs(c, prev, ShelfMiddle):
			t.setShelf(c, prev, true, ShelfEnd)
		}
	}
	t.setShelf(c, pos, false, ShelfAlone)
}
