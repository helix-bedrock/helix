package wither

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/world/cube"
)

// proof are the blocks a wither never breaks, BDS's fixed list. Liquids are not on it: its break
// removes water and lava like any block.
var proof = map[string]struct{}{
	blockname.Bedrock: {}, blockname.EndPortal: {}, blockname.EndPortalFrame: {},
	blockname.CommandBlock: {}, blockname.RepeatingCommandBlock: {}, blockname.ChainCommandBlock: {},
	blockname.Barrier: {}, blockname.InvisibleBedrock: {}, blockname.BorderBlock: {},
	blockname.Allow: {}, blockname.Deny: {}, blockname.Chalkboard: {}, blockname.Camera: {},
	blockname.StructureBlock: {}, blockname.StructureVoid: {}, blockname.ReinforcedDeepslate: {},
}

// Spares reports a block a wither and the blast of its skulls never break.
func Spares(name string) bool {
	_, ok := proof[name]
	return ok
}

// Breaks reports whether a wither breaks the block; obsidian only when that is set.
func Breaks(name string, obsidian bool) bool {
	return !Spares(name) && (obsidian || name != blockname.Obsidian)
}

// Cells are the blocks its box grown by grow holds, both corners included. BDS rounds the box's sides
// toward zero, not down.
func Cells(b behavior.Box, grow int) (lo, hi cube.Pos) {
	return cube.Pos{int(b.Min.X) - grow, int(b.Min.Y) - grow, int(b.Min.Z) - grow},
		cube.Pos{int(b.Max.X) + grow, int(b.Max.Y) + grow, int(b.Max.Z) + grow}
}

// How far past its box a charge hurts: to the sides, up and down, and further down for who stands there.
const (
	ramSide = 1
	ramUp   = 4
	ramFeet = 2
)

// RamBox is the box of a charging wither whose hits it deals.
func RamBox(b behavior.Box) behavior.Box {
	b.Min.X, b.Min.Y, b.Min.Z = b.Min.X-ramSide, b.Min.Y-ramUp, b.Min.Z-ramSide
	b.Max.X, b.Max.Y, b.Max.Z = b.Max.X+ramSide, b.Max.Y+ramUp, b.Max.Z+ramSide
	return b
}

// Rams reports whether feet at p are in the [RamBox].
func Rams(b behavior.Box, p behavior.Vec3) bool {
	return p.X >= b.Min.X && p.X <= b.Max.X && p.Y >= b.Min.Y-ramFeet && p.Y <= b.Max.Y && p.Z >= b.Min.Z && p.Z <= b.Max.Z
}

// A wither that is built.
const (
	// BuildLift is how far above the bottom block's floor it appears.
	BuildLift = 0.05
	// BuildPuffs is how many particles show it.
	BuildPuffs = 120
	// PuffSize is the size of those particles, the data of their level event.
	PuffSize = 15
	// PuffHeight is how high the cloud of particles is.
	PuffHeight = 3.9
	// PuffDrop is how far below where it appears the cloud starts.
	PuffDrop = 2

	// headroom is how far above the bottom of the dimension a skull must be placed at least.
	headroom = 2
	// quarter is the yaw of one whose arms run north to south.
	quarter = 90
)

// Blocks names the block at a place, "" for one that is not loaded.
type Blocks func(pos cube.Pos) string

// SkullBuilds reports whether the block called name placed at y can complete a wither in a dimension
// that starts at floor.
func SkullBuilds(name string, y, floor int) bool {
	return name == blockname.WitherSkeletonSkull && y >= floor+headroom
}

// Parts are the blocks of the wither the skull at pos completes and the yaw it looks along: the three
// skulls, the body, its two arms and the block at the bottom, when they stand as
//
//	^^^
//	###
//	~#~
//
// with ^ the skulls, # blocks soul names and ~ air, standing or lying any way round. The skull may be
// any of the three.
func Parts(at Blocks, soul func(name string) bool, pos cube.Pos) (parts [7]cube.Pos, yaw float32, ok bool) {
	return frame(at, soul, pos, func(p cube.Pos) bool { return at(p) == blockname.WitherSkeletonSkull }, skullRows)
}

// Body reports whether pos is one of the nine places of a wither's body, the frame of [Parts] with
// anything where its skulls go: where a dispenser may put a wither skull.
func Body(at Blocks, soul func(name string) bool, pos cube.Pos) bool {
	_, _, ok := frame(at, soul, pos, func(cube.Pos) bool { return true }, frameRows)
	return ok
}

// The rows of the frame pos may be in, counted from its skulls' row.
const (
	skullRows = 1
	frameRows = 3
)

// frame finds the wither's frame of [Parts] with pos in one of its first rows, top saying what may
// stand where its skulls go.
func frame(at Blocks, soul func(name string) bool, pos cube.Pos, top func(cube.Pos) bool, rows int) (parts [7]cube.Pos, yaw float32, ok bool) {
	ground := func(p cube.Pos) bool { return soul(at(p)) }
	for _, up := range [6]cube.Face{cube.FaceUp, cube.FaceDown, cube.FaceNorth, cube.FaceSouth, cube.FaceWest, cube.FaceEast} {
		down := up.Opposite()
		for _, arm := range [3]cube.Face{cube.FaceEast, cube.FaceSouth, cube.FaceUp} {
			if arm == up || arm == down {
				continue
			}
			row := pos
			for range rows {
				for _, mid := range [3]cube.Pos{row, row.Side(arm), row.Side(arm.Opposite())} {
					a, b := mid.Side(arm), mid.Side(arm.Opposite())
					if !top(mid) || !top(a) || !top(b) {
						continue
					}
					body := mid.Side(down)
					feet := body.Side(down)
					armA, armB := body.Side(arm), body.Side(arm.Opposite())
					if !ground(body) || !ground(feet) || !ground(armA) || !ground(armB) ||
						at(feet.Side(arm)) != blockname.Air || at(feet.Side(arm.Opposite())) != blockname.Air {
						continue
					}
					if arm == cube.FaceSouth {
						yaw = quarter
					}
					return [7]cube.Pos{mid, a, b, body, armA, armB, feet}, yaw, true
				}
				row = row.Side(up)
			}
		}
	}
	return parts, 0, false
}

// EachBreak calls fn for every cell from lo to hi, x then z then y, that holds a block the wither
// breaks ([Breaks]); name is the name of the block in a cell, "" for none. It reports a call.
func EachBreak(lo, hi cube.Pos, name func(cube.Pos) string, obsidian bool, fn func(cube.Pos)) bool {
	broke := false
	for x := lo[0]; x <= hi[0]; x++ {
		for z := lo[2]; z <= hi[2]; z++ {
			for y := lo[1]; y <= hi[1]; y++ {
				at := cube.Pos{x, y, z}
				if n := name(at); n != "" && n != blockname.Air && Breaks(n, obsidian) {
					fn(at)
					broke = true
				}
			}
		}
	}
	return broke
}
