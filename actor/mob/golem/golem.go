// Package golem is the iron, snow and copper golems' own numbers and rules, as BDS has them: the
// iron golem's throw and cracks, the patterns of blocks that build each, and the copper golem's
// oxidation stages and statue poses.
//
// API: internal (one family's own numbers; actor/mob is the way to a golem).
package golem

import (
	"slices"

	"github.com/helix-bedrock/entity/eventname"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix/internal/nbtnum"
)

const (
	// SoundThrow is played at an iron golem for every attack, hit or not.
	SoundThrow = "throw"
	// SoundCrack is played at one when a hurt changes its cracks.
	SoundCrack = "irongolem.crack"

	// SnowLift is how far above the bottom snow block a built snow golem appears.
	SnowLift = 0.05
	// EventFromPlayer is the event of a built iron golem, which never turns on players.
	EventFromPlayer = "minecraft:from_player"

	// lift is how fast a hit throws its target up, on top of the normal knockback.
	lift = 0.4
	// crackStep is how much health each of the iron golem's cracks stands for, crackMost the
	// highest level, no crack at all.
	crackStep = 25
	crackMost = 3
)

// Lift is the upward speed an iron golem's hit adds to a target of the knockback resistance.
func Lift(resistance float32) float32 { return lift * max(1-resistance, 0) }

// CrackLevel is which crack an iron golem shows at the health: 0 the most cracked, 3 none. The
// client draws the cracks from the health.
func CrackLevel(health int32) int32 { return min(max(health, 0)/crackStep, crackMost) }

// Blocks names the block at a place, "" for one that is not loaded.
type Blocks func(pos cube.Pos) string

// Head reports whether the block is one that completes a golem: a carved or lit pumpkin.
func Head(name string) bool { return name == blockname.CarvedPumpkin || name == blockname.LitPumpkin }

// IronParts are the blocks of the iron golem under the head, from the head down, when they stand as
//
//	~^~
//	###
//	~#~
//
// with ^ the pumpkin, # iron blocks and ~ air, upright with the arms along X or Z.
func IronParts(at Blocks, head cube.Pos) ([5]cube.Pos, bool) {
	body := head.Side(cube.FaceDown)
	feet := body.Side(cube.FaceDown)
	if at(body) != blockname.IronBlock || at(feet) != blockname.IronBlock {
		return [5]cube.Pos{}, false
	}
	for _, arm := range [2][2]cube.Face{{cube.FaceWest, cube.FaceEast}, {cube.FaceNorth, cube.FaceSouth}} {
		a, b := body.Side(arm[0]), body.Side(arm[1])
		if at(a) != blockname.IronBlock || at(b) != blockname.IronBlock {
			continue
		}
		if at(head.Side(arm[0])) != blockname.Air || at(head.Side(arm[1])) != blockname.Air ||
			at(feet.Side(arm[0])) != blockname.Air || at(feet.Side(arm[1])) != blockname.Air {
			continue
		}
		return [5]cube.Pos{head, a, body, b, feet}, true
	}
	return [5]cube.Pos{}, false
}

// SnowParts are the blocks of the snow golem under the head, from the head down: two snow blocks.
func SnowParts(at Blocks, head cube.Pos) ([3]cube.Pos, bool) {
	body := head.Side(cube.FaceDown)
	feet := body.Side(cube.FaceDown)
	return [3]cube.Pos{head, body, feet}, at(body) == blockname.Snow && at(feet) == blockname.Snow
}

// Body reports the body of a snow, copper or iron golem under head, which a carved or lit pumpkin
// there would complete.
func Body(at Blocks, head cube.Pos) bool {
	if _, ok := SnowParts(at, head); ok {
		return true
	}
	if _, ok := CopperOf(at(head.Side(cube.FaceDown))); ok {
		return true
	}
	_, ok := IronParts(at, head)
	return ok
}

// Copper is the copper block a copper golem is built on.
type Copper struct {
	// stage is its oxidation stage, 0 fresh to 3 oxidized.
	stage int
	// waxed says it is waxed.
	waxed bool
}

// copperEvents are the copper golem's spawn events by oxidation stage.
var copperEvents = [...]string{
	eventname.FromPlayerDefault, eventname.FromPlayerExposed, eventname.FromPlayerWeathered, eventname.FromPlayerOxidized,
}

// copperBlocks are the full copper blocks by oxidation stage, not waxed and waxed.
var copperBlocks = [...][2]string{
	{blockname.CopperBlock, blockname.WaxedCopper},
	{blockname.ExposedCopper, blockname.WaxedExposedCopper},
	{blockname.WeatheredCopper, blockname.WaxedWeatheredCopper},
	{blockname.OxidizedCopper, blockname.WaxedOxidizedCopper},
}

// copperChests are the copper chests, as copperBlocks.
var copperChests = [...][2]string{
	{blockname.CopperChest, blockname.WaxedCopperChest},
	{blockname.ExposedCopperChest, blockname.WaxedExposedCopperChest},
	{blockname.WeatheredCopperChest, blockname.WaxedWeatheredCopperChest},
	{blockname.OxidizedCopperChest, blockname.WaxedOxidizedCopperChest},
}

// CopperOf is the copper of a full copper block; false for any other block.
func CopperOf(name string) (Copper, bool) {
	for stage, blocks := range copperBlocks {
		if i := slices.Index(blocks[:], name); i >= 0 {
			return Copper{stage: stage, waxed: i == 1}, true
		}
	}
	return Copper{}, false
}

// Chest is the copper chest the block becomes when the golem is built: of its stage and wax.
func (c Copper) Chest() string { return copperChests[c.stage][nbtnum.Bool(c.waxed)] }

// Event is the spawn event of the golem built on it, which starts at the block's stage.
func (c Copper) Event() string { return copperEvents[c.stage] }
