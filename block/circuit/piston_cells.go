package circuit

import (
	"slices"

	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// pistonStep is one block of a move: the block at at goes one on along move, the piston
// standing at home as it goes.
type pistonStep struct {
	at, home cube.Pos
	move     pistonFacing
}

// moves sorts the blocks of the move, farthest along first, and yields each with the way it
// goes, before anything has moved: the piston standing at home moves blocks the way its block
// there points when expanding, the other way when drawing in. Once it carried itself it
// stands in the moving block it went into, so the way is that block's.
func (e *pistonEntity) moves(r *world.Region, pos cube.Pos, expanding bool) func(yield func(pistonStep) bool) {
	return func(yield func(pistonStep) bool) {
		t := e.t
		way := func(home cube.Pos) pistonFacing {
			b := t.moving
			if home == pos {
				b, _ = r.Block(pos, 0)
			}
			f := t.facingOf(b)
			if !expanding {
				return f.opposite()
			}
			return f
		}
		sortAlong(e.attached, pos, way(pos))
		home := pos
		for _, at := range e.attached {
			move := way(home)
			if !yield(pistonStep{at: at, home: home, move: move}) {
				return
			}
			if at == home {
				home = at.Side(pistonFaces[move])
			}
		}
	}
}

// keepOperatorBlocks takes out of the move about to start, the piston at pos with its arm's
// cell at front, every block that would go into a cell holding a block only an operator may
// break, or that holds one in its liquid layer, and then every block that would go into the
// place of one taken out, until none is left: those stay where they are and the rest of the
// move goes on. It is all decided before anything moves, the piston carrying itself too, so
// nothing is lost or doubled and no moving block is left without its piston. False when an
// extend would set its arm over such a block or one that stays, which stops it as a block in
// the way does. Helix's own rule, stricter than BDS, unless the settings let pistons
// overwrite those blocks.
func (e *pistonEntity) keepOperatorBlocks(r *world.Region, pos, front cube.Pos, expanding bool) bool {
	t := e.t
	e.kept = e.kept[:0]
	if t.settings.Get().Piston.OverwriteOperatorBlocks {
		return true
	}
	for {
		stays, found := cube.Pos{}, false
		for s := range e.moves(r, pos, expanding) {
			to := s.at.Side(pistonFaces[s.move])
			if t.operatorOnlyAt(r, s.at) || t.operatorOnlyAt(r, to) || slices.Contains(e.kept, to) {
				stays, found = s.at, true
				break
			}
		}
		if !found {
			break
		}
		e.attached = slices.DeleteFunc(e.attached, func(p cube.Pos) bool { return p == stays })
		e.kept = append(e.kept, stays)
	}
	return !expanding || t.mayOverwrite(r, front) && !slices.Contains(e.kept, front)
}

// mayOverwrite reports whether a piston may clear or write over the cell at pos: it holds no
// block only an operator may break, or the settings let pistons overwrite them.
func (t *Ticker) mayOverwrite(r *world.Region, pos cube.Pos) bool {
	return t.settings.Get().Piston.OverwriteOperatorBlocks || !t.operatorOnlyAt(r, pos)
}

// operatorOnlyAt reports whether the cell at pos holds a block only an operator may break,
// in either layer, or a moving block that carries one.
func (t *Ticker) operatorOnlyAt(r *world.Region, pos cube.Pos) bool {
	for layer := range uint8(2) {
		b, ok := r.Block(pos, layer)
		if ok && attach.OperatorOnly.Of(t.blocks, b) {
			return true
		}
	}
	if be, ok := r.BlockEntity(pos); ok {
		if m, ok := be.(*movingEntity); ok {
			return attach.OperatorOnly.Of(t.blocks, m.block) || attach.OperatorOnly.Of(t.blocks, m.liquid)
		}
	}
	return false
}

// sortAlong puts the blocks farthest along move first (BDS's sort), which is
// also the order BDS sets them down in.
func sortAlong(l []cube.Pos, pos cube.Pos, move pistonFacing) {
	step := pos.Side(pistonFaces[move])
	dx, dy, dz := step[0]-pos[0], step[1]-pos[1], step[2]-pos[2]
	slices.SortStableFunc(l, func(a, b cube.Pos) int {
		da := (a[0]-pos[0])*dx + (a[1]-pos[1])*dy + (a[2]-pos[2])*dz
		db := (b[0]-pos[0])*dx + (b[1]-pos[1])*dy + (b[2]-pos[2])*dz
		return db - da
	})
}
