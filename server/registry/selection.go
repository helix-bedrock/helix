package registry

import (
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/world/cube"
)

// Selection (outline) shapes: the box a player's look meets and the client outlines, for the
// blocks that have no collision box. BDS's outline is the block's visual shape for its state.
// Values matched against BDS (helix-memory research note block-selection-shapes-1.26.70,
// sections 1 to 9), read in BDS 1.21.3; the 1.26.70 constants are still to be checked for
// all of them, and the crop formulas of potatoes, beetroot and carrots are the only ones also
// seen in 1.26.70.
//
// Not verified even in 1.21.3 (taken from the nearest verified block): pitcher_plant (taken
// to be a double plant), wildflowers (taken as pink_petals), copper_torch (the torch shape),
// the flower boxes (the bush default; the flower class's own box was not read), wither_rose
// (a flower) and the order of the vine bits.
//
// Random XZ offset: 1.21.3 shifts the outline of double plants, coral plants and standing
// coral fans by a position hash; 1.26.70 no longer has those constants and moved offsets to
// a data-driven component, so whether its outline is shifted is not known. No offset is
// applied here (an in-game check: compare a tall grass's outline with Helix's look).
//
// Blocks with no selection shape here yet (not read): crimson and warped roots and fungi,
// torchflower, eyeblossoms, bush, firefly_bush, short and tall dry grass, cactus_flower,
// leaf_litter, resin_clump.

// SelectionOf is the selection shape of the named block in the state, nil for a block with
// none known (its collision boxes, if any, are then what a look meets).
func SelectionOf(name string, s map[string]any) []Box {
	switch {
	case name == blockname.Frame || name == blockname.GlowFrame:
		return frameSelection(s)
	case name == blockname.StandingBanner || blockfamily.StandingSign.Has(name):
		return []Box{{0.25, 0, 0.25, 0.75, 1, 0.75}}
	case blockfamily.WallSign.Has(name):
		return wallSignSelection(s)
	case blockfamily.HangingSign.Has(name):
		return hangingSignSelection(s)
	case name == blockname.WallBanner:
		return wallBannerSelection(s)
	case blockfamily.Button.Has(name):
		return buttonSelection(s)
	case name == blockname.Lever:
		return leverSelection(s)
	case isTorch(name):
		return torchSelection(s)
	case bushSelected(name):
		return []Box{bushSelection}
	case name == blockname.SweetBerryBush:
		if num(s, statename.Growth) == 0 {
			return []Box{{0.3, 0, 0.3, 0.7, 0.5, 0.7}}
		}
		return []Box{{0.1, 0, 0.1, 0.9, 1, 0.9}}
	case blockfamily.PressurePlate.Has(name):
		top := float32(0.0625)
		if num(s, statename.RedstoneSignal) > 0 {
			top = 0.03125
		}
		return []Box{{0.0625, 0, 0.0625, 0.9375, top, 0.9375}}
	case name == blockname.Rail || name == blockname.GoldenRail || name == blockname.DetectorRail || name == blockname.ActivatorRail:
		if direction.Rail(num(s, statename.RailDirection)).Ascends() { //nolint:gosec // 0 to 9
			return []Box{{0, 0, 0, 1, 0.5, 1}}
		}
		return []Box{{0, 0, 0, 1, 0.0625, 1}}
	case name == blockname.TripWire:
		return tripwireSelection(s)
	case name == blockname.TripwireHook:
		return tripwireHookSelection(s)
	case name == blockname.Carrots:
		return cropSelection(float32(min(num(s, statename.Growth), 7)+1) * 0.1)
	case name == blockname.Potatoes || name == blockname.Beetroot:
		return cropSelection(float32(min(num(s, statename.Growth), 7)+1) * 0.6 / 7)
	case name == blockname.Wheat:
		// BDS's base crop formula: a fully grown wheat's outline is taller than its block.
		return cropSelection(float32(min(num(s, statename.Growth), 7)+1) * wheatStep)
	case name == blockname.TorchflowerCrop || name == blockname.WitherRose:
		return []Box{bushSelection}
	case name == blockname.PitcherCrop:
		return pitcherCropSelection(s)
	case doublePlant(name):
		if num(s, statename.UpperBlockBit) != 0 {
			return []Box{bushSelection}
		}
		return []Box{{0.3, 0, 0.3, 0.7, 1, 0.7}}
	case name == blockname.ShortGrass || name == blockname.Fern || name == blockname.Seagrass:
		return []Box{{0.1, 0, 0.1, 0.9, 0.8, 0.9}}
	case name == blockname.BrownMushroom || name == blockname.RedMushroom:
		return []Box{{0.3, 0, 0.3, 0.7, 0.4, 0.7}}
	case name == blockname.NetherSprouts:
		return []Box{{0.15, 0, 0.15, 0.85, 0.3, 0.85}}
	case name == blockname.HangingRoots:
		return []Box{{0.15, 0.7, 0.15, 0.85, 1, 0.85}}
	case name == blockname.PinkPetals || name == blockname.Wildflowers:
		return []Box{{0, 0, 0, 1, 0.1875, 1}}
	case name == blockname.RedstoneWire:
		return []Box{{0, 0, 0, 1, 0.0625, 1}}
	case name == blockname.Web || name == blockname.SmallDripleafBlock || name == blockname.Kelp || name == blockname.Portal ||
		name == blockname.Fire || name == blockname.SoulFire:
		// Full cubes: the portal's axis does not matter. Fire's is not moved to its block
		// (SelectionRuleOf).
		return []Box{fullSelection}
	case name == blockname.SeaPickle:
		return []Box{{0, 0, 0, 1, 0.5, 1}}
	case name == blockname.NetherWart:
		return []Box{{0, 0, 0, 1, float32(num(s, statename.Age)+1) * 0.25, 1}}
	case name == blockname.Cactus:
		return []Box{{0.0625, 0, 0.0625, 0.9375, 1, 0.9375}}
	case blockfamily.CoralWallFan.Has(name):
		return coralWallFanSelection(s)
	case blockfamily.CoralFan.Has(name):
		return []Box{{0.2, 0, 0.2, 0.8, 0.4, 0.8}}
	case coralPlant(name):
		return []Box{{0.1, 0, 0.1, 0.9, 0.8, 0.9}}
	case name == blockname.Vine:
		return vineSelection(int32(num(s, statename.VineDirectionBits)))
	case name == blockname.GlowLichen || name == blockname.SculkVein:
		return multiFaceSelection(int32(num(s, statename.MultiFaceDirectionBits)))
	}
	return nil
}

// SelectionRule is how a state's Selection boxes are placed in the world.
type SelectionRule uint8

// The selection rules.
const (
	// SelectionAtBlock moves the boxes to the block's position, as every outline is.
	SelectionAtBlock SelectionRule = iota
	// SelectionUnmoved leaves the boxes where they are, at the world's origin: BDS's fire and
	// soul fire outline is the unit cube without the block position added (a BDS quirk, kept),
	// so a look meets a fire block only at the origin block.
	SelectionUnmoved
	// SelectionVine is a vine with no side bit: its outline depends on the blocks above and
	// below (VineSelection); Selection holds the full cube it has when neither holds it.
	SelectionVine
)

// SelectionRuleOf is the selection rule of the named block in the state.
func SelectionRuleOf(name string, s map[string]any) SelectionRule {
	switch name {
	case blockname.Fire, blockname.SoulFire:
		return SelectionUnmoved
	case blockname.Vine:
		if num(s, statename.VineDirectionBits) == 0 {
			return SelectionVine
		}
	}
	return SelectionAtBlock
}

// VineSelection is the outline of a vine with no side bit, as BDS works it out from its
// neighbours: above says the block above can hold it, below the block below. Only the block
// above gives the top 1/16 slab, only the block below the bottom one; both or neither give
// the full cube.
func VineSelection(above, below bool) Box {
	const thin = 0.0625
	switch {
	case above && !below:
		return Box{0, 1 - thin, 0, 1, 1, 1}
	case below && !above:
		return Box{0, 0, 0, 1, thin, 1}
	}
	return fullSelection
}

// wheatStep is the base crop class's height a growth stage: 1/7, as BDS stores it.
const wheatStep = 0.14285715

// fullSelection is the whole block as an outline.
var fullSelection = Box{0, 0, 0, 1, 1, 1}

// doublePlant reports the two-block plants of BDS's double plant class (and pitcher_plant,
// taken to share it).
func doublePlant(name string) bool {
	switch name {
	case blockname.Sunflower, blockname.Lilac, blockname.TallGrass, blockname.LargeFern, blockname.RoseBush, blockname.Peony, blockname.PitcherPlant:
		return true
	}
	return false
}

// coralPlant reports the coral plants, live and dead (not their blocks or fans).
func coralPlant(name string) bool {
	switch name {
	case blockname.TubeCoral, blockname.BrainCoral, blockname.BubbleCoral, blockname.FireCoral, blockname.HornCoral,
		blockname.DeadTubeCoral, blockname.DeadBrainCoral, blockname.DeadBubbleCoral, blockname.DeadFireCoral, blockname.DeadHornCoral:
		return true
	}
	return false
}

// pitcherCropSelection is a pitcher crop's by growth (0 to 4) and half (upper_block_bit).
func pitcherCropSelection(s map[string]any) []Box {
	g := num(s, statename.Growth)
	if num(s, statename.UpperBlockBit) != 0 {
		if g == 3 {
			return []Box{{0.1875, 0, 0.1875, 0.8125, 0.6875, 0.8125}}
		}
		return []Box{{0.1875, 0, 0.1875, 0.8125, 0.9375, 0.8125}}
	}
	switch g {
	case 0:
		return []Box{{0.3125, -0.0625, 0.3125, 0.6875, 0.1875, 0.6875}}
	case 1:
		return []Box{{0.1875, -0.0625, 0.1875, 0.8125, 0.875, 0.8125}}
	}
	return []Box{{0.1875, -0.0625, 0.1875, 0.8125, 1, 0.8125}}
}

// coralWallFanSelection is a wall fan by coral_direction: the fan's box moved 0.2
// toward the wall it hangs on.
func coralWallFanSelection(s map[string]any) []Box {
	switch eastFirst(s, statename.CoralDirection) {
	case direction.East:
		return []Box{{0.4, 0.3, 0.2, 1, 0.7, 0.8}}
	case direction.West:
		return []Box{{0, 0.3, 0.2, 0.6, 0.7, 0.8}}
	case direction.South:
		return []Box{{0.2, 0.3, 0.4, 0.8, 0.7, 1}}
	}
	return []Box{{0.2, 0.3, 0, 0.8, 0.7, 0.6}}
}

// vineSelection is a vine's outline by vine_direction_bits: a 1/16 slab against its one side, the full cube for two sides or more. With no
// side bit it is the full cube here and its neighbours decide (VineSelection).
func vineSelection(bits int32) []Box {
	const thin = 0.0625
	switch bits & direction.VineBits {
	case direction.South.VineBit():
		return []Box{{0, 0, 1 - thin, 1, 1, 1}}
	case direction.West.VineBit():
		return []Box{{0, 0, 0, thin, 1, 1}}
	case direction.North.VineBit():
		return []Box{{0, 0, 0, 1, 1, thin}}
	case direction.East.VineBit():
		return []Box{{1 - thin, 0, 0, 1, 1, 1}}
	}
	return []Box{fullSelection}
}

// multiFaceBoxes are the 1/16 slabs of a multi-face block (glow lichen, sculk vein) by the face
// it clings to.
var multiFaceBoxes = [6]Box{
	cube.FaceDown: {0, 0, 0, 1, 0.0625, 1}, cube.FaceUp: {0, 0.9375, 0, 1, 1, 1},
	cube.FaceNorth: {0, 0, 0, 1, 1, 0.0625}, cube.FaceSouth: {0, 0, 0.9375, 1, 1, 1},
	cube.FaceWest: {0, 0, 0, 0.0625, 1, 1}, cube.FaceEast: {0.9375, 0, 0, 1, 1, 1},
}

// multiFaceSelection is the box around the slabs of every face in bits; the full cube for
// none.
func multiFaceSelection(bits int32) []Box {
	var out Box
	found := false
	for face, f := range multiFaceBoxes {
		if bits&direction.MultiFaceBit(cube.Face(face)) == 0 {
			continue
		}
		if !found {
			out, found = f, true
			continue
		}
		for k := range 3 {
			out[k], out[k+3] = min(out[k], f[k]), max(out[k+3], f[k+3])
		}
	}
	if !found {
		return []Box{fullSelection}
	}
	return []Box{out}
}

// bushSelection is BDS's default outline of the bush family (flowers, saplings, dead bush).
var bushSelection = Box{0.3, 0, 0.3, 0.7, 0.6, 0.7}

// bushSelected reports a plant read to use the bush family's default outline: the small
// flowers, the tree saplings and the dead bush.
func bushSelected(name string) bool {
	switch name {
	case blockname.Dandelion, blockname.Poppy, blockname.BlueOrchid, blockname.Allium, blockname.AzureBluet, blockname.RedTulip, blockname.OrangeTulip, blockname.WhiteTulip,
		blockname.PinkTulip, blockname.OxeyeDaisy, blockname.Cornflower, blockname.LilyOfTheValley, blockname.Deadbush:
		return true
	}
	return blockfamily.Sapling.Has(name) && name != blockname.BambooSapling
}

// isTorch reports the torches: wall-or-floor torches sharing the torch's outline (the
// copper, coloured and underwater torches are taken to share it too; their own outline code
// was not read).
func isTorch(name string) bool {
	switch name {
	case blockname.Torch, blockname.SoulTorch, blockname.RedstoneTorch, blockname.UnlitRedstoneTorch, blockname.CopperTorch, blockname.UnderwaterTorch,
		blockname.ColoredTorchBlue, blockname.ColoredTorchGreen, blockname.ColoredTorchPurple, blockname.ColoredTorchRed:
		return true
	}
	return false
}

// frameSelection is an item frame's: a 1/16 thick board on the face facing_direction names,
// inset by 1/8 on its other axes unless it holds a map or photo (item_frame_map_bit,
// item_frame_photo_bit). A facing past 5 is the whole inset cube.
func frameSelection(s map[string]any) []Box {
	a, b := float32(0.125), float32(0.875)
	if num(s, statename.ItemFrameMapBit) != 0 || num(s, statename.ItemFramePhotoBit) != 0 {
		a, b = 0, 1
	}
	const thin = 0.0625
	switch facing(s) {
	case cube.FaceDown:
		return []Box{{a, 1 - thin, a, b, 1, b}}
	case cube.FaceUp:
		return []Box{{a, 0, a, b, thin, b}}
	case cube.FaceNorth:
		return []Box{{a, a, 1 - thin, b, b, 1}}
	case cube.FaceSouth:
		return []Box{{a, a, 0, b, b, thin}}
	case cube.FaceWest:
		return []Box{{1 - thin, a, a, 1, b, b}}
	case cube.FaceEast:
		return []Box{{0, a, a, thin, b, b}}
	}
	return []Box{{a, a, a, b, b, b}}
}

// wallSignSelection is a wall sign's board against the side facing_direction faces
// away from; any other facing is the whole block.
func wallSignSelection(s map[string]any) []Box {
	const lo, hi, d = 0.28125, 0.78125, 0.125
	switch facing(s) {
	case cube.FaceNorth:
		return []Box{{0, lo, 1 - d, 1, hi, 1}}
	case cube.FaceSouth:
		return []Box{{0, lo, 0, 1, hi, d}}
	case cube.FaceWest:
		return []Box{{1 - d, lo, 0, 1, hi, 1}}
	case cube.FaceEast:
		return []Box{{0, lo, 0, d, hi, 1}}
	}
	return []Box{{0, 0, 0, 1, 1, 1}}
}

// hangingSignSelection is a hanging sign's: a full-height board through the middle, across x
// for west and east, across z for the rest; hanging and attachment do not matter.
func hangingSignSelection(s map[string]any) []Box {
	if f := facing(s); f == cube.FaceWest || f == cube.FaceEast {
		return []Box{{0.375, 0, 0, 0.625, 1, 1}}
	}
	return []Box{{0, 0, 0.375, 1, 1, 0.625}}
}

// wallBannerSelection is a wall banner's cloth against the side facing_direction (2 to 5)
// faces away from; any other facing has none.
func wallBannerSelection(s map[string]any) []Box {
	const hi, d = 0.78125, 0.125
	switch facing(s) {
	case cube.FaceNorth:
		return []Box{{0, 0, 1 - d, 1, hi, 1}}
	case cube.FaceSouth:
		return []Box{{0, 0, 0, 1, hi, d}}
	case cube.FaceWest:
		return []Box{{1 - d, 0, 0, 1, hi, 1}}
	case cube.FaceEast:
		return []Box{{0, 0, 0, d, hi, 1}}
	}
	return nil
}

// buttonSelection is a button 6/16 wide and 4/16 high on the face facing_direction names,
// 2/16 deep, 1/16 while pressed (button_pressed_bit); a facing past 5 has none.
func buttonSelection(s map[string]any) []Box {
	d := float32(0.125)
	if num(s, statename.ButtonPressedBit) != 0 {
		d = 0.0625
	}
	switch facing(s) {
	case cube.FaceDown:
		return []Box{{0.3125, 1 - d, 0.375, 0.6875, 1, 0.625}}
	case cube.FaceUp:
		return []Box{{0.3125, 0, 0.375, 0.6875, d, 0.625}}
	case cube.FaceNorth:
		return []Box{{0.3125, 0.375, 1 - d, 0.6875, 0.625, 1}}
	case cube.FaceSouth:
		return []Box{{0.3125, 0.375, 0, 0.6875, 0.625, d}}
	case cube.FaceWest:
		return []Box{{1 - d, 0.375, 0.3125, 1, 0.625, 0.6875}}
	case cube.FaceEast:
		return []Box{{0, 0.375, 0.3125, d, 0.625, 0.6875}}
	}
	return nil
}

// leverSelection is a lever's base and handle by lever_direction; on or off does not matter.
func leverSelection(s map[string]any) []Box {
	switch text(s, statename.LeverDirection) {
	case statename.ValueDownEastWest, statename.ValueDownNorthSouth:
		return []Box{{0.25, 0.4, 0.25, 0.75, 1, 0.75}}
	case statename.ValueEast:
		return []Box{{0, 0.25, 0.3125, 0.375, 0.75, 0.6875}}
	case statename.ValueWest:
		return []Box{{0.625, 0.25, 0.3125, 1, 0.75, 0.6875}}
	case statename.ValueSouth:
		return []Box{{0.3125, 0.25, 0, 0.6875, 0.75, 0.375}}
	case statename.ValueNorth:
		return []Box{{0.3125, 0.25, 0.625, 0.6875, 0.75, 1}}
	}
	return []Box{{0.25, 0, 0.25, 0.75, 0.6, 0.75}}
}

// torchSelection is a torch leaning off the wall its torch_facing_direction leans away from,
// or standing (top, unknown).
func torchSelection(s map[string]any) []Box {
	switch text(s, statename.TorchFacingDirection) {
	case statename.ValueWest:
		return []Box{{0, 0.2, 0.35, 0.3, 0.8, 0.65}}
	case statename.ValueEast:
		return []Box{{0.7, 0.2, 0.35, 1, 0.8, 0.65}}
	case statename.ValueNorth:
		return []Box{{0.35, 0.2, 0, 0.65, 0.8, 0.3}}
	case statename.ValueSouth:
		return []Box{{0.35, 0.2, 0.7, 0.65, 0.8, 1}}
	}
	return []Box{{0.4, 0, 0.4, 0.6, 0.6, 0.6}}
}

// tripwireSelection is a tripwire's thin layer: low on the ground, half a block when
// suspended and not attached, a raised strip when suspended and attached.
func tripwireSelection(s map[string]any) []Box {
	switch {
	case num(s, statename.SuspendedBit) == 0:
		return []Box{{0, 0, 0, 1, 0.09375, 1}}
	case num(s, statename.AttachedBit) == 0:
		return []Box{{0, 0, 0, 1, 0.5, 1}}
	}
	return []Box{{0, 0.0625, 0, 1, 0.15625, 1}}
}

// tripwireHookSelection is a tripwire hook on its wall, by its direction.
func tripwireHookSelection(s map[string]any) []Box {
	switch directionOf(s) {
	case direction.South:
		return []Box{{0.375, 0.0625, 0, 0.625, 0.5625, 0.375}}
	case direction.West:
		return []Box{{0.625, 0.0625, 0.375, 1, 0.5625, 0.625}}
	case direction.North:
		return []Box{{0, 0.0625, 0.375, 0.375, 0.5625, 0.625}}
	}
	return []Box{{0.375, 0.0625, 0.625, 0.625, 0.5625, 1}}
}

// cropSelection is a crop's whole-block-wide box h high.
func cropSelection(h float32) []Box { return []Box{{0, 0, 0, 1, h, 1}} }

// The outline BDS 1.26.70's fences and walls clip every ray against, whatever shape the ray
// asks for (a projectile's collision, the camera's, a look's outline): one box, around their
// collision boxes on x and z, lower than those (helix-memory research note
// aabb-clip-1.26.70, outline of fences and walls).
const (
	// fenceOutlineTop is the top of a fence's outline.
	fenceOutlineTop = 1
	// wallOutlineTop is the top of a wall's outline with a post or a tall arm.
	wallOutlineTop = 0.9999
	// wallOutlineLow is the top of a wall's outline with neither.
	wallOutlineLow = 0.8125
)

// wallArmStates are a wall's four arm states.
var wallArmStates = [...]string{
	statename.WallConnectionTypeNorth, statename.WallConnectionTypeEast,
	statename.WallConnectionTypeSouth, statename.WallConnectionTypeWest,
}

// outlineTop returns the top of the one outline box the block's own clip tests every ray
// against, for the shape rule and state; false for a rule whose clip tests its shape.
func outlineTop(rule data.ShapeRule, s map[string]any) (float32, bool) {
	switch rule {
	case data.ShapeFence:
		return fenceOutlineTop, true
	case data.ShapeWall:
		if num(s, statename.WallPostBit) != 0 {
			return wallOutlineTop, true
		}
		for _, arm := range wallArmStates {
			if s[arm] == statename.ValueTall {
				return wallOutlineTop, true
			}
		}
		return wallOutlineLow, true
	}
	return 0, false
}

// rayOutline returns the one box the named block's own clip tests every ray against: the
// box around its collision boxes, from its foot to the rule's outline top; false for a block
// whose clip tests its shape (see Properties.RayOutline).
func rayOutline(c *data.Collision, name string, s map[string]any, collision []Box) ([]Box, bool) {
	comp, ok := c.Computed[name]
	if !ok || len(collision) == 0 {
		return nil, false
	}
	top, ok := outlineTop(comp.Rule, s)
	if !ok {
		return nil, false
	}
	out := collision[0]
	for _, b := range collision[1:] {
		for k := range 3 {
			out[k], out[k+3] = min(out[k], b[k]), max(out[k+3], b[k+3])
		}
	}
	out[1], out[4] = 0, top
	return []Box{out}, true
}
