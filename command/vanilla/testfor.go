package vanilla

import (
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/world/cube"
)

// /testfor, /testforblock and /testforblocks as BDS 1.26.70 has them.

var testForSpec = command.Spec{
	Name: "testfor", Description: "commands.testfor.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{testFor{}},
}

// testFor is /testfor <victim>.
type testFor struct {
	Victim command.Targets
}

// Run names what the selector found, each a success of its own (measured on BDS 1.26.70);
// finding nothing already failed the line.
func (c testFor) Run(_ command.Source, out *command.Output) {
	out.Success("commands.testfor.success", targetNames(c.Victim.List))
	for range len(c.Victim.List) - 1 {
		out.Succeed()
	}
}

// targetNames are the targets' names, joined as BDS joins them in one message.
func targetNames(list []command.Target) string {
	names := make([]string, len(list))
	for i, t := range list {
		names[i] = t.Name()
	}
	return strings.Join(names, ", ")
}

var testForBlockSpec = command.Spec{
	Name: "testforblock", Description: "commands.testforblock.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{testForBlock{}},
}

// testForBlock is /testforblock <position> <tileName> [blockStates].
type testForBlock struct {
	Position    command.BlockPosition
	TileName    command.Block
	BlockStates command.Optional[command.BlockStates]
}

// Run compares the block there with the one named; states left out match any value.
func (c testForBlock) Run(src command.Source, out *command.Output) {
	if player.RunAtBlock(src, out, cube.Pos(c.Position.Resolve(src)), c.Run) {
		return
	}
	pos := cube.Pos(c.Position.Resolve(src))
	s, ok := spaceOf(src)
	if !ok || !s.loaded(box{pos, pos}) {
		out.Fail("commands.testforblock.outOfWorld")
		return
	}
	want, ok := s.block(out, c.TileName, c.BlockStates.Value)
	if !ok {
		return
	}
	blocks := s.h.Registry().Blocks
	got, ok := s.r.Block(pos, 0)
	if !ok {
		got = blocks.Air() // above or below the build height
	}
	x, y, z := strconv.Itoa(pos[0]), strconv.Itoa(pos[1]), strconv.Itoa(pos[2])
	switch {
	case !want.SameType(s.h, got):
		out.Fail("commands.testforblock.failed.tile", x, y, z, "%"+blockLangKey(blocks.Name(got)), "%"+blockLangKey(blocks.Name(want.ID)))
	case !want.Matches(s.h, got):
		out.Fail("commands.testforblock.failed.data", x, y, z)
	default:
		out.Success("commands.testforblock.success", x, y, z)
	}
}

var testForBlocksSpec = command.Spec{
	Name: "testforblocks", Description: "commands.testforblocks.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{testForBlocks{}},
}

// testMode is whether /testforblocks looks at the source's air.
type testMode string

// Type is the enum's name in BDS.
func (testMode) Type() string { return "TestForBlocksMode" }

// Options are the modes.
func (testMode) Options(command.Source) []string { return []string{"masked", "all"} }

// testForBlocks is /testforblocks <begin> <end> <destination> [masked|all].
type testForBlocks struct {
	Begin       command.BlockPosition
	End         command.BlockPosition
	Destination command.BlockPosition
	Mode        command.Optional[testMode]
}

// Run compares the two areas, blocks, states and block entities.
func (c testForBlocks) Run(src command.Source, out *command.Output) {
	if player.RunAtBlock(src, out, cube.Pos(c.Begin.Resolve(src)), c.Run) {
		return
	}
	s, ok := spaceOf(src)
	from := boxOf(src, c.Begin, c.End)
	to := from.at(cube.Pos(c.Destination.Resolve(src)))
	if !ok || !s.inWorld(from) || !s.inWorld(to) {
		out.Fail("commands.generic.outOfWorld")
		return
	}
	if n := from.volume(s.scanMax()); n > s.scanMax() {
		out.Fail("commands.compare.tooManyBlocks", strconv.Itoa(n), strconv.Itoa(s.scanMax()))
		return
	}
	air, count := s.h.Registry().Blocks.Air(), 0
	for x := from.lo[0]; x <= from.hi[0]; x++ {
		for y := from.lo[1]; y <= from.hi[1]; y++ {
			for z := from.lo[2]; z <= from.hi[2]; z++ {
				a := cube.Pos{x, y, z}
				b := cube.Pos{x + to.lo[0] - from.lo[0], y + to.lo[1] - from.lo[1], z + to.lo[2] - from.lo[2]}
				ida, _ := s.r.Block(a, 0)
				if ida == air && c.Mode.Value == "masked" {
					continue
				}
				if idb, _ := s.r.Block(b, 0); ida != idb || !s.h.SameBlockData(s.r, a, b) {
					out.Fail("commands.compare.failed")
					return
				}
				count++
			}
		}
	}
	out.Success("commands.compare.success", strconv.Itoa(count))
}
