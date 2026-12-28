package circuit_test

import (
	"math"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/servertest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// boltBlock is one block of the piston bolt, relative to its corner.
type boltBlock struct {
	x, y, z int
	name    string
	states  map[string]any
}

// pistonBoltBlocks is a player-built piston bolt: an observer starts a line of pistons
// that push the lanes beside a rail, and the pushes carry a minecart from the rail on the
// gold block over three curves to the rail on the emerald block.
var pistonBoltBlocks = []boltBlock{
	{0, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{0, 1, 3, blockname.WhiteStainedGlass, map[string]any{}},
	{0, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{0, 2, 0, blockname.WhiteConcrete, map[string]any{}},
	{0, 2, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{0, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{0, 2, 3, blockname.WhiteStainedGlass, map[string]any{}},
	{0, 2, 4, blockname.WhiteConcrete, map[string]any{}},
	{0, 3, 0, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueNone, statename.RedstoneNorth: statename.ValueSide, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueSide, statename.RedstoneWest: statename.ValueNone}},
	{0, 3, 1, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueSide, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueNone}},
	{0, 3, 3, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueSide, statename.RedstoneWest: statename.ValueNone}},
	{0, 3, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueNone, statename.RedstoneNorth: statename.ValueSide, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueSide, statename.RedstoneWest: statename.ValueNone}},
	{1, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{1, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{1, 2, 0, blockname.UnpoweredRepeater, map[string]any{statename.CardinalDirection: statename.ValueEast, statename.RepeaterDelay: int32(3)}},
	{1, 2, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{1, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{1, 2, 3, blockname.WhiteConcrete, map[string]any{}},
	{1, 2, 4, blockname.UnpoweredRepeater, map[string]any{statename.CardinalDirection: statename.ValueEast, statename.RepeaterDelay: int32(3)}},
	{1, 3, 1, blockname.Piston, map[string]any{statename.FacingDirection: int32(4)}},
	{1, 3, 3, blockname.Piston, map[string]any{statename.FacingDirection: int32(4)}},
	{2, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{2, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{2, 2, 0, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{2, 2, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{2, 2, 2, blockname.EmeraldBlock, map[string]any{}},
	{2, 2, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{2, 3, 2, blockname.Rail, map[string]any{statename.RailDirection: int32(1)}},
	{3, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{3, 1, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{3, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{3, 2, 0, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueNone, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueSide, statename.RedstoneWest: statename.ValueSide}},
	{3, 2, 1, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueSide, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueNone}},
	{3, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{3, 2, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{3, 3, 1, blockname.WhiteStainedGlassPane, map[string]any{statename.ConnectionEast: uint8(0), statename.ConnectionNorth: uint8(0), statename.ConnectionSouth: uint8(0), statename.ConnectionWest: uint8(0)}},
	{3, 3, 3, blockname.WhiteStainedGlassPane, map[string]any{statename.ConnectionEast: uint8(1), statename.ConnectionNorth: uint8(0), statename.ConnectionSouth: uint8(0), statename.ConnectionWest: uint8(0)}},
	{4, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{4, 1, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{4, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{4, 2, 0, blockname.WhiteConcrete, map[string]any{}},
	{4, 2, 1, blockname.UnpoweredRepeater, map[string]any{statename.CardinalDirection: statename.ValueWest, statename.RepeaterDelay: int32(1)}},
	{4, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{4, 2, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{4, 3, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{4, 3, 1, blockname.EndRod, map[string]any{statename.FacingDirection: int32(2)}},
	{4, 3, 3, blockname.WhiteStainedGlassPane, map[string]any{statename.ConnectionEast: uint8(1), statename.ConnectionNorth: uint8(0), statename.ConnectionSouth: uint8(0), statename.ConnectionWest: uint8(1)}},
	{5, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{5, 1, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{5, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{5, 2, 0, blockname.UnpoweredRepeater, map[string]any{statename.CardinalDirection: statename.ValueEast, statename.RepeaterDelay: int32(1)}},
	{5, 2, 1, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{5, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{5, 2, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{5, 3, 1, blockname.Piston, map[string]any{statename.FacingDirection: int32(1)}},
	{5, 3, 3, blockname.WhiteStainedGlassPane, map[string]any{statename.ConnectionEast: uint8(1), statename.ConnectionNorth: uint8(0), statename.ConnectionSouth: uint8(0), statename.ConnectionWest: uint8(1)}},
	{6, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{6, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{6, 2, 0, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueUp, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{6, 2, 1, blockname.WhiteConcrete, map[string]any{}},
	{6, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{6, 2, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{6, 3, 1, blockname.StickyPiston, map[string]any{statename.FacingDirection: int32(4)}},
	{6, 3, 3, blockname.WhiteStainedGlassPane, map[string]any{statename.ConnectionEast: uint8(1), statename.ConnectionNorth: uint8(0), statename.ConnectionSouth: uint8(0), statename.ConnectionWest: uint8(1)}},
	{7, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{7, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{7, 2, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{7, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{7, 2, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{7, 3, 0, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueSide, statename.RedstoneWest: statename.ValueSide}},
	{7, 3, 1, blockname.StickyPiston, map[string]any{statename.FacingDirection: int32(5)}},
	{7, 3, 2, blockname.Rail, map[string]any{statename.RailDirection: int32(8)}},
	{7, 3, 3, blockname.WhiteStainedGlassPane, map[string]any{statename.ConnectionEast: uint8(1), statename.ConnectionNorth: uint8(0), statename.ConnectionSouth: uint8(0), statename.ConnectionWest: uint8(1)}},
	{8, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{8, 1, 3, blockname.WhiteStainedGlass, map[string]any{}},
	{8, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{8, 2, 0, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueUp}},
	{8, 2, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{8, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{8, 2, 3, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueSide, statename.RedstoneWest: statename.ValueNone}},
	{8, 2, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueNone, statename.RedstoneNorth: statename.ValueSide, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{8, 3, 3, blockname.WhiteStainedGlassPane, map[string]any{statename.ConnectionEast: uint8(0), statename.ConnectionNorth: uint8(0), statename.ConnectionSouth: uint8(0), statename.ConnectionWest: uint8(1)}},
	{9, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{9, 1, 3, blockname.WhiteStainedGlass, map[string]any{}},
	{9, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{9, 2, 0, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{9, 2, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{9, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{9, 2, 3, blockname.UnpoweredRepeater, map[string]any{statename.CardinalDirection: statename.ValueWest, statename.RepeaterDelay: int32(1)}},
	{9, 2, 4, blockname.WhiteConcrete, map[string]any{}},
	{9, 3, 1, blockname.WhiteStainedGlassPane, map[string]any{statename.ConnectionEast: uint8(1), statename.ConnectionNorth: uint8(0), statename.ConnectionSouth: uint8(0), statename.ConnectionWest: uint8(0)}},
	{9, 3, 3, blockname.EndRod, map[string]any{statename.FacingDirection: int32(3)}},
	{9, 3, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{10, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{10, 1, 3, blockname.WhiteStainedGlass, map[string]any{}},
	{10, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{10, 2, 0, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{10, 2, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{10, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{10, 2, 3, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{10, 2, 4, blockname.UnpoweredRepeater, map[string]any{statename.CardinalDirection: statename.ValueEast, statename.RepeaterDelay: int32(1)}},
	{10, 3, 1, blockname.WhiteStainedGlassPane, map[string]any{statename.ConnectionEast: uint8(1), statename.ConnectionNorth: uint8(0), statename.ConnectionSouth: uint8(0), statename.ConnectionWest: uint8(1)}},
	{10, 3, 3, blockname.Piston, map[string]any{statename.FacingDirection: int32(1)}},
	{11, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{11, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{11, 2, 0, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{11, 2, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{11, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{11, 2, 3, blockname.WhiteConcrete, map[string]any{}},
	{11, 2, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueUp, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{11, 3, 1, blockname.WhiteStainedGlassPane, map[string]any{statename.ConnectionEast: uint8(1), statename.ConnectionNorth: uint8(0), statename.ConnectionSouth: uint8(0), statename.ConnectionWest: uint8(1)}},
	{11, 3, 3, blockname.StickyPiston, map[string]any{statename.FacingDirection: int32(4)}},
	{12, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{12, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{12, 2, 0, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{12, 2, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{12, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{12, 2, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{12, 3, 1, blockname.WhiteStainedGlassPane, map[string]any{statename.ConnectionEast: uint8(1), statename.ConnectionNorth: uint8(0), statename.ConnectionSouth: uint8(0), statename.ConnectionWest: uint8(1)}},
	{12, 3, 2, blockname.Rail, map[string]any{statename.RailDirection: int32(7)}},
	{12, 3, 3, blockname.StickyPiston, map[string]any{statename.FacingDirection: int32(5)}},
	{12, 3, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueSide, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{13, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{13, 1, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{13, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{13, 2, 0, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueNone, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueSide, statename.RedstoneWest: statename.ValueSide}},
	{13, 2, 1, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueSide, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueNone}},
	{13, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{13, 2, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueUp}},
	{13, 3, 1, blockname.WhiteStainedGlassPane, map[string]any{statename.ConnectionEast: uint8(0), statename.ConnectionNorth: uint8(0), statename.ConnectionSouth: uint8(0), statename.ConnectionWest: uint8(1)}},
	{14, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{14, 1, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{14, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{14, 2, 0, blockname.WhiteConcrete, map[string]any{}},
	{14, 2, 1, blockname.UnpoweredRepeater, map[string]any{statename.CardinalDirection: statename.ValueWest, statename.RepeaterDelay: int32(1)}},
	{14, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{14, 2, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{14, 3, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{14, 3, 1, blockname.EndRod, map[string]any{statename.FacingDirection: int32(2)}},
	{15, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{15, 1, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{15, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{15, 2, 0, blockname.UnpoweredRepeater, map[string]any{statename.CardinalDirection: statename.ValueEast, statename.RepeaterDelay: int32(1)}},
	{15, 2, 1, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{15, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{15, 2, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{15, 3, 1, blockname.Piston, map[string]any{statename.FacingDirection: int32(1)}},
	{16, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{16, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{16, 2, 0, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueUp, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{16, 2, 1, blockname.WhiteConcrete, map[string]any{}},
	{16, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{16, 2, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{16, 3, 1, blockname.StickyPiston, map[string]any{statename.FacingDirection: int32(4)}},
	{17, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{17, 1, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{17, 2, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{17, 2, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{17, 2, 2, blockname.GoldBlock, map[string]any{}},
	{17, 2, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueSide}},
	{17, 3, 0, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueSide, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueSide, statename.RedstoneWest: statename.ValueSide}},
	{17, 3, 1, blockname.StickyPiston, map[string]any{statename.FacingDirection: int32(5)}},
	{17, 3, 2, blockname.Rail, map[string]any{statename.RailDirection: int32(8)}},
	{18, 0, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{18, 0, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{18, 0, 3, blockname.WhiteStainedGlass, map[string]any{}},
	{18, 0, 4, blockname.WhiteStainedGlass, map[string]any{}},
	{18, 1, 0, blockname.WhiteStainedGlass, map[string]any{}},
	{18, 1, 1, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueNone, statename.RedstoneNorth: statename.ValueUp, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueSide, statename.RedstoneWest: statename.ValueNone}},
	{18, 1, 2, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueNone, statename.RedstoneNorth: statename.ValueSide, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueSide, statename.RedstoneWest: statename.ValueNone}},
	{18, 1, 3, blockname.UnpoweredRepeater, map[string]any{statename.CardinalDirection: statename.ValueNorth, statename.RepeaterDelay: int32(0)}},
	{18, 1, 4, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueNone, statename.RedstoneNorth: statename.ValueSide, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueNone, statename.RedstoneWest: statename.ValueUp}},
	{18, 2, 0, blockname.RedstoneWire, map[string]any{statename.RedstoneEast: statename.ValueNone, statename.RedstoneNorth: statename.ValueNone, statename.RedstoneSignal: int32(0), statename.RedstoneSouth: statename.ValueSide, statename.RedstoneWest: statename.ValueUp}},
	{18, 2, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{18, 2, 2, blockname.WhiteStainedGlass, map[string]any{}},
	{18, 2, 3, blockname.WhiteStainedGlass, map[string]any{}},
	{19, 1, 2, blockname.WhiteConcrete, map[string]any{}},
	{19, 2, 1, blockname.WhiteStainedGlass, map[string]any{}},
	{19, 2, 2, blockname.Observer, map[string]any{statename.MinecraftFacingDirection: statename.ValueUp, statename.PoweredBit: uint8(0)}},
	{19, 2, 3, blockname.WhiteStainedGlass, map[string]any{}},
}

// TestPistonBoltCarriesCart runs the piston bolt and checks that the cart ends where it does
// in BDS 1.26.70: on the straight rail over the emerald block, at x 2.885, z 2.5.
func TestPistonBoltCarriesCart(t *testing.T) {
	s, _ := servertest.Run(t, servertest.Config(t))
	d := s.Host().Overworld()
	ticket := d.KeepLoaded(world.Radius(16, 8, 20), true)
	defer ticket.Release()
	const oy = 100
	run := func(fn func(r *world.Region)) {
		regiontest.Run(d, mcdb.ChunkPos{}, fn)
	}
	servertest.WaitFor(t, "chunks", func() bool {
		ok := false
		run(func(r *world.Region) { ok = servertest.SquareLoaded(r, 2) })
		return ok
	})
	blocks := s.Registry().Blocks
	place := func(r *world.Region, b boltBlock) {
		id, ok := blocks.Block(b.name)
		if !ok {
			t.Fatalf("no block %s", b.name)
		}
		all := map[string]any{}
		for k, v := range blocks.States(id) {
			all[k] = v
		}
		for k, v := range b.states {
			all[k] = v
		}
		if id, ok = blocks.StateID(b.name, all); !ok {
			t.Fatalf("no state %s %v", b.name, b.states)
		}
		r.SetBlock(cube.Pos{b.x, oy + b.y, b.z}, 0, id)
	}
	var cart *world.Entity
	run(func(r *world.Region) {
		for _, b := range pistonBoltBlocks {
			place(r, b)
		}
		cart = s.Host().SpawnMinecart(d, "minecraft:minecart", mgl32.Vec3{17.5, oy + 3, 2.5}).Entity()
	})
	var tick int64
	run(func(r *world.Region) { tick = r.CurrentTick() })
	servertest.WaitFor(t, "the circuits to settle", func() bool {
		var now int64
		run(func(r *world.Region) { now = r.CurrentTick() })
		return now >= tick+40
	})
	// Placing a block in front of the observer fires it, as a player placing one would.
	run(func(r *world.Region) {
		place(r, boltBlock{19, 3, 2, blockname.Stone, nil})
		r.UpdateNeighbours(cube.Pos{19, oy + 3, 2})
		tick = r.CurrentTick()
	})
	// Each tick's cart x and z as BDS logged them (BDS 1.26.70 with a gdb trace): a push
	// and the snap onto the next rail come in the same tick, as BDS ticks actors after the
	// pistons (block actors).
	want := [][2]float32{{13.51, 2.25}, {12.3175, 2.8175}, {8.51, 2.8175}, {7.2838, 2.2162}, {3.51, 2.2162}, {2.885, 2.5}}
	var got [][2]float32
	var start mgl32.Vec3
	run(func(*world.Region) { start = cart.Position() })
	ran := make(chan struct{})
	var look func(r *world.Region) // in every tick: a look now and then misses some
	look = func(r *world.Region) {
		if p := cart.Position(); (len(got) > 0 || p != start) && len(got) < len(want) {
			got = append(got, [2]float32{p[0], p[2]})
		}
		if r.CurrentTick() >= tick+60 {
			close(ran)
			return
		}
		d.RunAt(mcdb.ChunkPos{}, look)
	}
	d.RunAt(mcdb.ChunkPos{}, look)
	select {
	case <-ran:
	case <-time.After(testwait.Limit):
		t.Fatal("the bolt never ran")
	}
	for i, w := range want {
		if i >= len(got) || math.Abs(float64(got[i][0]-w[0])) > 1e-3 || math.Abs(float64(got[i][1]-w[1])) > 1e-3 {
			t.Fatalf("cart %d ticks after the first push at x, z %v, want %v", i, got, want)
		}
	}
	var pos mgl32.Vec3
	run(func(r *world.Region) { pos = cart.Position() })
	if math.Abs(float64(pos[0]-2.885)) > 1e-3 || math.Abs(float64(pos[2]-2.5)) > 1e-3 {
		t.Fatalf("cart at %v, want x 2.885, z 2.5 (on the rail over the emerald block)", pos)
	}
}
