package vanilla

import (
	"strconv"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/world/cube"
)

// /clone as BDS 1.26.70 has it: everything is read first, a move then empties the source, and
// the copies are set before any neighbour is told, so overlapping copies come out whole.

var cloneSpec = command.Spec{
	Name: commandname.Clone, Permission: command.GameDirectors,
	Overloads: []command.Runnable{cloneAll{}, cloneFiltered{}},
}

// maskMode is /clone's replace or masked word.
type maskMode string

// Type is the enum's name in BDS.
func (maskMode) Type() string { return commandenum.MaskMode }

// cloneMode is what /clone does with overlaps and the source.
type cloneMode string

// Type is the enum's name in BDS.
func (cloneMode) Type() string { return commandenum.CloneMode }

// cloneAll is /clone <begin> <end> <destination> [replace|masked] [normal|force|move].
type cloneAll struct {
	Begin       command.BlockPosition
	End         command.BlockPosition
	Destination command.BlockPosition
	MaskMode    command.Optional[maskMode]
	CloneMode   command.Optional[cloneMode]
}

// cloneFiltered is /clone <begin> <end> <destination> filtered <normal|force|move> <tileName>
// [blockStates].
type cloneFiltered struct {
	Begin       command.BlockPosition
	End         command.BlockPosition
	Destination command.BlockPosition
	MaskMode    command.Literal `cmd:"filtered"`
	CloneMode   cloneMode
	TileName    command.Block
	BlockStates command.Optional[command.BlockStates]
}

// Run copies every block, or every one but air.
func (c cloneAll) Run(src command.Source, out *command.Output) {
	if player.RunAtBlock(src, out, cube.Pos(c.Begin.Resolve(src)), c.Run) {
		return
	}
	s, ok := spaceOf(src)
	if !ok {
		out.Fail(messagekey.CommandsGenericOutOfWorld)
		return
	}
	area := boxOf(src, c.Begin, c.End)
	to := area.at(cube.Pos(c.Destination.Resolve(src)))
	masked := c.MaskMode.Value == commandword.Masked
	if !masked && c.CloneMode.Value != commandword.Force && area.touches(to) {
		out.Fail(messagekey.CommandsCloneNoOverlap)
		return
	}
	air := s.h.Registry().Blocks.Air()
	s.clone(out, area, to, c.CloneMode.Value, func(id uint32) bool { return !masked || id != air })
}

// Run copies only the block named.
func (c cloneFiltered) Run(src command.Source, out *command.Output) {
	if player.RunAtBlock(src, out, cube.Pos(c.Begin.Resolve(src)), c.Run) {
		return
	}
	s, ok := spaceOf(src)
	if !ok {
		out.Fail(messagekey.CommandsGenericOutOfWorld)
		return
	}
	b, ok := s.block(out, c.TileName, c.BlockStates.Value)
	if !ok {
		return
	}
	area := boxOf(src, c.Begin, c.End)
	s.clone(out, area, area.at(cube.Pos(c.Destination.Resolve(src))), c.CloneMode, func(id uint32) bool { return b.Matches(s.h, id) })
}

// scanMax is the most blocks /clone and /testforblocks cover in the space's dimension.
func (s blockSpace) scanMax() int { return (s.r.Dimension().Range()[1] + 1) << 11 }

// clone copies the blocks of from that want takes to the box to.
func (s blockSpace) clone(out *command.Output, from, to box, mode cloneMode, want func(id uint32) bool) {
	if !s.inWorld(from) || !s.inWorld(to) {
		out.Fail(messagekey.CommandsGenericOutOfWorld)
		return
	}
	if n := from.volume(s.scanMax()); n > s.scanMax() {
		out.Fail(messagekey.CommandsCloneTooManyBlocks, strconv.Itoa(n), strconv.Itoa(s.scanMax()))
		return
	}
	type copied struct {
		from, to cube.Pos
		b        player.BlockCopy
	}
	var list []copied
	for z := from.lo[2]; z <= from.hi[2]; z++ {
		for y := from.lo[1]; y <= from.hi[1]; y++ {
			for x := from.lo[0]; x <= from.hi[0]; x++ {
				pos := cube.Pos{x, y, z}
				if id, ok := s.r.Block(pos, 0); !ok || !want(id) {
					continue
				}
				if b, ok := s.h.CopyBlock(s.r, pos); ok {
					list = append(list, copied{from: pos, to: cube.Pos{x + to.lo[0] - from.lo[0], y + to.lo[1] - from.lo[1], z + to.lo[2] - from.lo[2]}, b: b})
				}
			}
		}
	}
	if mode == commandword.Move {
		for _, c := range list {
			s.h.ClearCopied(s.r, c.from)
		}
	}
	count := 0
	for _, c := range list {
		if s.h.PasteBlock(s.r, c.to, c.b) {
			count++
		}
	}
	for _, c := range list {
		if mode == commandword.Move {
			s.r.UpdateNeighbours(c.from)
		}
		s.h.SettleCommandBlock(s.r, c.to)
		s.r.UpdateNeighbours(c.to)
		s.h.TellCopiedBlock(s.r, c.to)
	}
	if count == 0 {
		out.Fail(messagekey.CommandsCloneFailed)
		return
	}
	out.Success(messagekey.CommandsCloneSuccess, strconv.Itoa(count))
}
