package player

import (
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Powered shelf rows, from BDS 1.26.60's shelf use listener and its row
// builders (two shelves, three): clicking a powered shelf swaps its
// whole row with the hotbar. The row is listed end, middle, start, and the list fills the
// hotbar from the right: the last shelf takes slots 6 to 8, the one before it 3 to 5, the
// first 0 to 2, so a lone shelf swaps with slots 6 to 8. Each hotbar slot swaps with the
// shelf slot of the same place, unless both are empty or the hotbar item is locked. The
// circuit package links the rows (powered_shelf_type).
const (
	// shelfRowSize is the most shelves a row holds, filling the hotbar.
	shelfRowSize = 3
)

// rowPlace is one shelf of a row and where it stands.
type rowPlace struct {
	sh  *Shelf
	pos cube.Pos
}

// rowShelf is the shelf at pos when it is powered, faces dir and has the row place typ.
func (p *Player) rowShelf(r *world.Region, pos cube.Pos, dir direction.Cardinal, typ int32) (*rowPlace, bool) {
	block, ok := r.Block(pos, 0)
	if !ok || !blockfamily.Shelf.Has(p.s.reg.Blocks.Name(block)) {
		return nil, false
	}
	states := p.s.reg.Blocks.States(block)
	if powered, _ := states[statename.PoweredBit].(uint8); powered == 0 || circuit.ShelfDirection(states) != dir {
		return nil, false
	}
	if typ2, _ := states[statename.PoweredShelfType].(int32); typ2 != typ {
		return nil, false
	}
	sh, ok := ShelfAt(r, pos)
	if !ok {
		return nil, false
	}
	return &rowPlace{sh: sh, pos: pos}, true
}

// shelfRow is the row of the powered shelf at pos, listed end, middle, start and filled
// from the right; false if its row is broken.
func (p *Player) shelfRow(r *world.Region, pos cube.Pos, states map[string]any) ([shelfRowSize]*rowPlace, bool) {
	var row [shelfRowSize]*rowPlace
	dir := circuit.ShelfDirection(states)
	typ, _ := states[statename.PoweredShelfType].(int32)
	sh, ok := ShelfAt(r, pos)
	if !ok {
		return row, false
	}
	self := &rowPlace{sh: sh, pos: pos}
	switch typ {
	case circuit.ShelfAlone:
		row[2] = self
		return row, true
	case circuit.ShelfStart:
		mid, okMid := p.rowShelf(r, circuit.ShelfSide(pos, dir, 1), dir, circuit.ShelfMiddle)
		end, okEnd := p.rowShelf(r, circuit.ShelfSide(pos, dir, 2), dir, circuit.ShelfEnd)
		if okMid && okEnd {
			return [shelfRowSize]*rowPlace{end, mid, self}, true
		}
		if end, ok := p.rowShelf(r, circuit.ShelfSide(pos, dir, 1), dir, circuit.ShelfEnd); ok {
			return [shelfRowSize]*rowPlace{nil, end, self}, true
		}
	case circuit.ShelfMiddle:
		end, okEnd := p.rowShelf(r, circuit.ShelfSide(pos, dir, 1), dir, circuit.ShelfEnd)
		start, okStart := p.rowShelf(r, circuit.ShelfSide(pos, dir, -1), dir, circuit.ShelfStart)
		if okEnd && okStart {
			return [shelfRowSize]*rowPlace{end, self, start}, true
		}
	case circuit.ShelfEnd:
		mid, okMid := p.rowShelf(r, circuit.ShelfSide(pos, dir, -1), dir, circuit.ShelfMiddle)
		start, okStart := p.rowShelf(r, circuit.ShelfSide(pos, dir, -2), dir, circuit.ShelfStart)
		if okMid && okStart {
			return [shelfRowSize]*rowPlace{self, mid, start}, true
		}
		if start, ok := p.rowShelf(r, circuit.ShelfSide(pos, dir, -1), dir, circuit.ShelfStart); ok {
			return [shelfRowSize]*rowPlace{nil, self, start}, true
		}
	}
	return row, false
}

// swapShelfRow swaps the powered shelf's row with the hotbar, with BDS's multi_swap sound
// when anything moved. False if the row is broken.
func (p *Player) swapShelfRow(r *world.Region, pos cube.Pos, states map[string]any) bool {
	row, ok := p.shelfRow(r, pos, states)
	if !ok {
		return false
	}
	inv := &p.inventory
	moved := false
	for i := range shelfRowSize * shelfSlots {
		at := row[i/shelfSlots]
		if at == nil {
			continue
		}
		slot := i % shelfSlots
		held, on := inv.main[i], at.sh.items[slot]
		if (held.Empty() && on.Empty()) || itemLocked(held) {
			continue
		}
		at.sh.SetItem(r, at.pos, slot, held)
		inv.main[i] = on
		p.sendSlot(i)
		moved = true
	}
	if moved {
		playSound(r, pos, soundEvent{name: packet.SoundEventMultiItemSwap, pos: blockVec(pos), extra: -1}, nil)
		p.flush()
	}
	return true
}
