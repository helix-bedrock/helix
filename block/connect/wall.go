package connect

import (
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/statename"
)

// groupWall is the group of walls in the connection rules: walls, panes, bars and
// fence gates along the arm let it connect; fences do not.
const groupWall = 2

// wallArms are a wall's arm states, with the side each looks at, the face of that
// neighbour which touches it, and the part of the wall the arm fills (the box the
// block above must overlap for the arm to be tall), as BDS has them.
var wallArms = [...]struct {
	state string
	side  cube.Face
	touch cube.Face
	box   registry.Box
}{
	{statename.WallConnectionTypeNorth, cube.FaceNorth, cube.FaceSouth, registry.Box{0.3125, 0, 0, 0.6875, 1, 0.25}},
	{statename.WallConnectionTypeEast, cube.FaceEast, cube.FaceWest, registry.Box{0.75, 0, 0.3125, 1, 1, 0.6875}},
	{statename.WallConnectionTypeSouth, cube.FaceSouth, cube.FaceNorth, registry.Box{0.3125, 0, 0.75, 0.6875, 1, 1}},
	{statename.WallConnectionTypeWest, cube.FaceWest, cube.FaceEast, registry.Box{0, 0, 0.3125, 0.25, 1, 0.6875}},
}

// wallPostBox is the middle of a wall, which the block above must overlap to keep a
// post on a straight wall with short arms.
var wallPostBox = registry.Box{0.25, 0, 0.25, 0.75, 1, 0.75}

// wallState is what a wall's state should be: each arm's value (statename.ValueNone,
// ValueShort or ValueTall, in wallArms order) and whether it has a post.
type wallState struct {
	arms [len(wallArms)]string
	post bool
}

// wallWanted works out the state a wall at pos should have, as BDS does: an arm for
// each neighbour that lets a wall connect (the connection rules), tall when the block
// above overlaps the arm, and a post unless the arms run straight through (see
// wallPost). A neighbour or block above in an unloaded chunk counts as air.
func (t *Table) wallWanted(r *world.Region, pos cube.Pos) wallState {
	var w wallState
	above, ok := r.Block(pos.Side(cube.FaceUp), 0)
	if !ok {
		above = t.blocks.Air()
	}
	for i, a := range wallArms {
		w.arms[i] = statename.ValueNone
		if n, ok := r.Block(pos.Side(a.side), 0); ok && t.accepts(n, groupWall, a.touch) {
			w.arms[i] = statename.ValueShort
			if t.coversFromAbove(above, a.box) {
				w.arms[i] = statename.ValueTall
			}
		}
	}
	w.post = t.wallPost(above, w.arms)
	return w
}

// wallPost reports whether a wall with arms and the block above should have a post, as
// BDS works it out: always under a wall with a post; else a wall whose arms run straight
// (two opposite arms of the same height and no others) has none, unless the block above
// covers its middle and the arms are short; any other wall (no arm, one arm, a corner, a
// T or a cross) has one.
func (t *Table) wallPost(above uint32, arms [len(wallArms)]string) bool {
	if v, ok := t.blocks.States(above)[statename.WallPostBit].(uint8); ok && v != 0 {
		return true
	}
	n, e, s, w := arms[0], arms[1], arms[2], arms[3]
	none := statename.ValueNone
	straightNS := n != none && n == s && e == none && w == none
	straightEW := e != none && e == w && n == none && s == none
	if !t.coversFromAbove(above, wallPostBox) {
		return !straightNS && !straightEW
	}
	switch {
	case straightNS:
		return n == statename.ValueShort
	case straightEW:
		return e == statename.ValueShort
	}
	return true
}

// coversFromAbove reports whether the outline of block, standing on top of the wall,
// overlaps box inside the wall. BDS grows the outline 0.01 up and down first, so a
// shape that starts at the bottom of the block above reaches into the wall.
func (t *Table) coversFromAbove(block uint32, box registry.Box) bool {
	p := t.blocks.Properties(block)
	boxes := p.Selection
	if boxes == nil {
		boxes = p.Collision
	}
	for _, b := range boxes {
		if b[0] < box[3] && b[3] > box[0] && b[2] < box[5] && b[5] > box[2] &&
			b[1]+1-0.01 < box[4] && b[4]+1+0.01 > box[1] {
			return true
		}
	}
	return false
}

// wallSame reports whether block already has the arms and post of w.
func (t *Table) wallSame(block uint32, w wallState) bool {
	cur := t.blocks.States(block)
	for i, a := range wallArms {
		if v, _ := cur[a.state].(string); v != w.arms[i] {
			return false
		}
	}
	post, _ := cur[statename.WallPostBit].(uint8)
	return (post != 0) == w.post
}

// wallWith returns block with the arms and post of w, or block itself if it has
// them already or no such state exists.
func (t *Table) wallWith(block uint32, w wallState) uint32 {
	if t.wallSame(block, w) {
		return block
	}
	cur := t.blocks.States(block)
	next := make(map[string]any, len(cur))
	for k, v := range cur {
		next[k] = v
	}
	for i, a := range wallArms {
		next[a.state] = w.arms[i]
	}
	post := uint8(0)
	if w.post {
		post = 1
	}
	next[statename.WallPostBit] = post
	if id, ok := t.blocks.StateID(t.blocks.Name(block), next); ok {
		return id
	}
	return block
}

// isWall reports whether block is a wall.
func (t *Table) isWall(block uint32) bool {
	return int(block) < len(t.group) && t.group[block] == groupWall
}

// wallChanged is a wall's part of a neighbour change, as BDS does it: nothing at once,
// but a tick in one tick's time when the wall's arms or post no longer fit (the tick
// then sets them, see wallTick). Any of the six neighbours counts, so a block placed or
// taken away above changes the arms' height and the post.
func (t *Table) wallChanged(r *world.Region, pos cube.Pos, block uint32) {
	if t.wallSame(block, t.wallWanted(r, pos)) || r.HasScheduledTick(pos, block) {
		return
	}
	r.ScheduleTick(pos, block, 1, 0)
}

// wallTick sets the arms and post of the wall at pos and tells its neighbours, so the
// wall below sees a new post or shape above it.
func (t *Table) wallTick(r *world.Region, pos cube.Pos, block uint32) {
	if next := t.wallWith(block, t.wallWanted(r, pos)); next != block {
		r.SetBlock(pos, 0, next)
		r.UpdateNeighbours(pos)
	}
}
