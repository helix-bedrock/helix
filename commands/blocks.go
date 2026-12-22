package commands

import (
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/player"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// /setblock and /fill as BDS 1.26.70 has them: messages, limits and order checked on the
// running server. Blocks need no support when a command sets them, but fall or pop at once
// when their neighbours are told. A command reaches the chunks of the region it runs on;
// anything else is answered as an unloaded place.

// blockSpace is the area a block command works in.
type blockSpace struct {
	// h and r are the server and the region whose blocks the command may touch.
	h *player.Host
	r *world.Region
}

// spaceOf is the blocks a command's source may read and change; false when it runs on no
// region (the console) or in a dimension other than its region's.
func spaceOf(src command.Source) (blockSpace, bool) {
	h, ok := player.SourceHost(src)
	r := player.SourceRegion(src)
	if !ok || r == nil || r.Dimension() != player.SourceDimension(src) {
		return blockSpace{}, false
	}
	return blockSpace{h: h, r: r}, true
}

// loaded reports whether every chunk of a box may be read and changed by a command: BDS's
// command area, granted only when each chunk is loaded and ticked in this tick or the one
// before, so a loaded chunk that nothing ticks (beside a simulation zone, a declared spawn or
// map area) counts as out of the world. While the world's ticks are frozen nothing ticks, and
// loaded is enough.
func (s blockSpace) loaded(b box) bool {
	frozen := !s.r.Simulating()
	for x := b.lo[0] >> 4; x <= b.hi[0]>>4; x++ {
		for z := b.lo[2] >> 4; z <= b.hi[2]>>4; z++ {
			recent, ok := s.r.ChunkTicked(mcdb.ChunkPos{int32(x), int32(z)}) //nolint:gosec // block X and Z fit int32 chunks
			if !ok || !recent && !frozen {
				return false
			}
		}
	}
	return true
}

// inArea reports whether the block at pos is in a chunk a command may use (blockSpace.loaded)
// in the source's dimension.
func inArea(src command.Source, pos cube.Pos) bool {
	s, ok := spaceOf(src)
	return ok && s.loaded(box{pos, pos})
}

// inWorld reports whether a box is inside the build height and loaded.
func (s blockSpace) inWorld(b box) bool {
	rg := s.r.Dimension().Range()
	return b.lo[1] >= rg[0] && b.hi[1] <= rg[1] && s.loaded(b)
}

// block is the block a command names; false after answering why there is none.
func (s blockSpace) block(out *command.Output, name command.Block, states command.BlockStates) (player.CommandBlockType, bool) {
	b, key, params := s.h.ParseCommandBlock(blockID(string(name)), states)
	if key != "" {
		out.Fail(key, params...)
		return b, false
	}
	return b, true
}

// box is a box of blocks, corners included.
type box struct{ lo, hi cube.Pos }

// boxOf is the box between two typed corners.
func boxOf(src command.Source, from, to command.BlockPosition) box {
	a, b := from.Resolve(src), to.Resolve(src)
	return box{
		lo: cube.Pos{min(a[0], b[0]), min(a[1], b[1]), min(a[2], b[2])},
		hi: cube.Pos{max(a[0], b[0]), max(a[1], b[1]), max(a[2], b[2])},
	}
}

// at is the same box with its lowest corner at pos.
func (b box) at(pos cube.Pos) box {
	return box{lo: pos, hi: cube.Pos{pos[0] + b.hi[0] - b.lo[0], pos[1] + b.hi[1] - b.lo[1], pos[2] + b.hi[2] - b.lo[2]}}
}

// volume is how many blocks the box holds, at most most+1 so it cannot overflow.
func (b box) volume(most int) int {
	n := 1
	for i := range b.lo {
		size := b.hi[i] - b.lo[i] + 1
		if size > 1<<31/n {
			return max(most+1, 1<<31-1)
		}
		n *= size
	}
	return n
}

// face reports whether pos is on the outside of the box.
func (b box) face(pos cube.Pos) bool {
	for i := range pos {
		if pos[i] == b.lo[i] || pos[i] == b.hi[i] {
			return true
		}
	}
	return false
}

// touches reports whether two boxes share a block.
func (b box) touches(o box) bool {
	for i := range b.lo {
		if b.lo[i] > o.hi[i] || b.hi[i] < o.lo[i] {
			return false
		}
	}
	return true
}

// displayName is a block's or item's name for a message: "Oak Log" for minecraft:oak_log.
func displayName(name string) string {
	words := strings.Split(name[strings.IndexByte(name, ':')+1:], "_")
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

var setBlockSpec = command.Spec{
	Name: "setblock", Description: "commands.setblock.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{setBlockStates{}, setBlockPlain{}},
}

// setBlockStates is /setblock <position> <tileName> <blockStates> [replace|destroy|keep].
type setBlockStates struct {
	Position         command.BlockPosition
	TileName         command.Block
	BlockStates      command.BlockStates
	OldBlockHandling command.Optional[command.SetBlockMode]
}

// setBlockPlain is /setblock <position> <tileName> [replace|destroy|keep].
type setBlockPlain struct {
	Position         command.BlockPosition
	TileName         command.Block
	OldBlockHandling command.Optional[command.SetBlockMode]
}

// Run sets the block without states.
func (c setBlockPlain) Run(src command.Source, out *command.Output) {
	setBlockStates{Position: c.Position, TileName: c.TileName, OldBlockHandling: c.OldBlockHandling}.Run(src, out)
}

// Run sets the block.
func (c setBlockStates) Run(src command.Source, out *command.Output) {
	if player.RunAtBlock(src, out, cube.Pos(c.Position.Resolve(src)), c.Run) {
		return
	}
	pos := cube.Pos(c.Position.Resolve(src))
	s, ok := spaceOf(src)
	if !ok || !s.loaded(box{pos, pos}) {
		out.Fail("commands.setblock.outOfWorld")
		return
	}
	b, ok := s.block(out, c.TileName, c.BlockStates)
	if !ok {
		return
	}
	old, inside := s.r.Block(pos, 0)
	air := s.h.Registry().Blocks.Air()
	rg := s.r.Dimension().Range()
	if !inside || pos[1] < rg[0] || pos[1] > rg[1] {
		out.Fail("commands.setblock.noChange")
		return
	}
	switch mode := c.OldBlockHandling.Value; {
	case mode == "keep" && old != air:
		out.Fail("commands.setblock.noChange")
		return
	case mode == "destroy":
		s.h.DestroyCommandBlock(s.r, pos)
		if b.ID == air {
			out.Success("commands.setblock.success")
			return
		}
	}
	if !s.h.PlaceCommandBlock(s.r, pos, b.ID) {
		out.Fail("commands.setblock.noChange")
		return
	}
	s.h.SettleCommandBlock(s.r, pos)
	s.r.UpdateNeighbours(pos)
	out.Success("commands.setblock.success")
}

var fillSpec = command.Spec{
	Name: "fill", Description: "commands.fill.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{fillStates{}, fillPlain{}, fillStatesReplace{}, fillReplace{}},
}

// fillStates is /fill <from> <to> <tileName> <blockStates> [outline|hollow|destroy|keep].
type fillStates struct {
	From             command.BlockPosition
	To               command.BlockPosition
	TileName         command.Block
	BlockStates      command.BlockStates
	OldBlockHandling command.Optional[command.FillMode]
}

// fillPlain is /fill <from> <to> <tileName> [outline|hollow|destroy|keep].
type fillPlain struct {
	From             command.BlockPosition
	To               command.BlockPosition
	TileName         command.Block
	OldBlockHandling command.Optional[command.FillMode]
}

// fillStatesReplace is /fill <from> <to> <tileName> <blockStates> replace [replaceTileName]
// [replaceBlockStates].
type fillStatesReplace struct {
	From               command.BlockPosition
	To                 command.BlockPosition
	TileName           command.Block
	BlockStates        command.BlockStates
	Replace            command.Literal `cmd:"replace"`
	ReplaceTileName    command.Optional[command.Block]
	ReplaceBlockStates command.Optional[command.BlockStates]
}

// fillReplace is /fill <from> <to> <tileName> replace [replaceTileName] [replaceBlockStates].
type fillReplace struct {
	From               command.BlockPosition
	To                 command.BlockPosition
	TileName           command.Block
	Replace            command.Literal `cmd:"replace"`
	ReplaceTileName    command.Optional[command.Block]
	ReplaceBlockStates command.Optional[command.BlockStates]
}

// Run fills with a mode.
func (c fillStates) Run(src command.Source, out *command.Output) {
	runFill(src, out, fillArgs{area: boxOf(src, c.From, c.To), block: c.TileName, states: c.BlockStates, mode: c.OldBlockHandling.Value})
}

// Run fills with a mode.
func (c fillPlain) Run(src command.Source, out *command.Output) {
	runFill(src, out, fillArgs{area: boxOf(src, c.From, c.To), block: c.TileName, mode: c.OldBlockHandling.Value})
}

// Run fills, only over the block named when one is.
func (c fillStatesReplace) Run(src command.Source, out *command.Output) {
	runFill(src, out, fillArgs{area: boxOf(src, c.From, c.To), block: c.TileName, states: c.BlockStates, over: c.ReplaceTileName, overStates: c.ReplaceBlockStates.Value})
}

// Run fills, only over the block named when one is.
func (c fillReplace) Run(src command.Source, out *command.Output) {
	runFill(src, out, fillArgs{area: boxOf(src, c.From, c.To), block: c.TileName, over: c.ReplaceTileName, overStates: c.ReplaceBlockStates.Value})
}

// fillMax is the most blocks one /fill covers.
const fillMax = 32768

// fillArgs are a /fill's arguments.
type fillArgs struct {
	area   box
	block  command.Block
	states command.BlockStates
	mode   command.FillMode
	// over, when set, is the only block that is filled over.
	over       command.Optional[command.Block]
	overStates command.BlockStates
}

// runFill sets every block of the area, then tells the neighbours of each.
func runFill(src command.Source, out *command.Output, a fillArgs) {
	if player.RunAtBlock(src, out, a.area.lo, func(src command.Source, out *command.Output) { runFill(src, out, a) }) {
		return
	}
	if n := a.area.volume(fillMax); n > fillMax {
		out.Fail("commands.fill.tooManyBlocks", strconv.Itoa(n), strconv.Itoa(fillMax))
		return
	}
	s, ok := spaceOf(src)
	if !ok || !s.inWorld(a.area) {
		out.Fail("commands.fill.outOfWorld")
		return
	}
	b, ok := s.block(out, a.block, a.states)
	if !ok {
		return
	}
	var over player.CommandBlockType
	if a.over.Set {
		if over, ok = s.block(out, a.over.Value, a.overStates); !ok {
			return
		}
	}
	air := s.h.Registry().Blocks.Air()
	var placed []cube.Pos
	lo, hi := a.area.lo, a.area.hi
	for x := lo[0]; x <= hi[0]; x++ {
		for y := lo[1]; y <= hi[1]; y++ {
			for z := lo[2]; z <= hi[2]; z++ {
				pos, id := cube.Pos{x, y, z}, b.ID
				old, _ := s.r.Block(pos, 0)
				switch {
				case a.over.Set && !over.Matches(s.h, old), a.mode == "keep" && old != air, a.mode == "outline" && !a.area.face(pos):
					continue
				case a.mode == "hollow" && !a.area.face(pos):
					id = air
				case a.mode == "destroy":
					s.h.DestroyCommandBlock(s.r, pos)
				}
				if s.h.PlaceCommandBlock(s.r, pos, id) {
					placed = append(placed, pos)
				}
			}
		}
	}
	for _, pos := range placed {
		s.h.SettleCommandBlock(s.r, pos)
		s.r.UpdateNeighbours(pos)
	}
	if len(placed) == 0 {
		out.Fail("commands.fill.success", "0")
		return
	}
	out.Success("commands.fill.success", strconv.Itoa(len(placed)))
}
