package registry

import "strings"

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
// (a flower) and the vine bit order (south 1, west 2, north 4, east 8).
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
	short := strings.TrimPrefix(name, "minecraft:")
	switch {
	case short == "frame" || short == "glow_frame":
		return frameSelection(s)
	case short == "standing_banner" || strings.HasSuffix(short, "standing_sign"):
		return []Box{{0.25, 0, 0.25, 0.75, 1, 0.75}}
	case strings.HasSuffix(short, "wall_sign"):
		return wallSignSelection(s)
	case strings.HasSuffix(short, "hanging_sign"):
		return hangingSignSelection(s)
	case short == "wall_banner":
		return wallBannerSelection(s)
	case strings.HasSuffix(short, "_button"):
		return buttonSelection(s)
	case short == "lever":
		return leverSelection(s)
	case isTorch(short):
		return torchSelection(s)
	case bushSelected(short):
		return []Box{bushSelection}
	case short == "sweet_berry_bush":
		if num(s, "growth") == 0 {
			return []Box{{0.3, 0, 0.3, 0.7, 0.5, 0.7}}
		}
		return []Box{{0.1, 0, 0.1, 0.9, 1, 0.9}}
	case strings.HasSuffix(short, "pressure_plate"):
		top := float32(0.0625)
		if num(s, "redstone_signal") > 0 {
			top = 0.03125
		}
		return []Box{{0.0625, 0, 0.0625, 0.9375, top, 0.9375}}
	case short == "rail" || short == "golden_rail" || short == "detector_rail" || short == "activator_rail":
		if d := num(s, "rail_direction"); d >= 2 && d <= 5 {
			return []Box{{0, 0, 0, 1, 0.5, 1}}
		}
		return []Box{{0, 0, 0, 1, 0.0625, 1}}
	case short == "trip_wire":
		return tripwireSelection(s)
	case short == "tripwire_hook":
		return tripwireHookSelection(s)
	case short == "carrots":
		return cropSelection(float32(min(num(s, "growth"), 7)+1) * 0.1)
	case short == "potatoes" || short == "beetroot":
		return cropSelection(float32(min(num(s, "growth"), 7)+1) * 0.6 / 7)
	case short == "wheat":
		// BDS's base crop formula: a fully grown wheat's outline is taller than its block.
		return cropSelection(float32(min(num(s, "growth"), 7)+1) * wheatStep)
	case short == "torchflower_crop" || short == "wither_rose":
		return []Box{bushSelection}
	case short == "pitcher_crop":
		return pitcherCropSelection(s)
	case doublePlant(short):
		if num(s, "upper_block_bit") != 0 {
			return []Box{bushSelection}
		}
		return []Box{{0.3, 0, 0.3, 0.7, 1, 0.7}}
	case short == "short_grass" || short == "fern" || short == "seagrass":
		return []Box{{0.1, 0, 0.1, 0.9, 0.8, 0.9}}
	case short == "brown_mushroom" || short == "red_mushroom":
		return []Box{{0.3, 0, 0.3, 0.7, 0.4, 0.7}}
	case short == "nether_sprouts":
		return []Box{{0.15, 0, 0.15, 0.85, 0.3, 0.85}}
	case short == "hanging_roots":
		return []Box{{0.15, 0.7, 0.15, 0.85, 1, 0.85}}
	case short == "pink_petals" || short == "wildflowers":
		return []Box{{0, 0, 0, 1, 0.1875, 1}}
	case short == "redstone_wire":
		return []Box{{0, 0, 0, 1, 0.0625, 1}}
	case short == "web" || short == "small_dripleaf_block" || short == "kelp" || short == "portal" ||
		short == "fire" || short == "soul_fire":
		// Full cubes: the portal's axis does not matter. Fire's is not moved to its block
		// (SelectionRuleOf).
		return []Box{fullSelection}
	case short == "sea_pickle":
		return []Box{{0, 0, 0, 1, 0.5, 1}}
	case short == "nether_wart":
		return []Box{{0, 0, 0, 1, float32(num(s, "age")+1) * 0.25, 1}}
	case short == "cactus":
		return []Box{{0.0625, 0, 0.0625, 0.9375, 1, 0.9375}}
	case strings.HasSuffix(short, "_coral_wall_fan"):
		return coralWallFanSelection(s)
	case strings.HasSuffix(short, "_coral_fan"):
		return []Box{{0.2, 0, 0.2, 0.8, 0.4, 0.8}}
	case coralPlant(short):
		return []Box{{0.1, 0, 0.1, 0.9, 0.8, 0.9}}
	case short == "vine":
		return vineSelection(num(s, "vine_direction_bits"))
	case short == "glow_lichen" || short == "sculk_vein":
		return multiFaceSelection(num(s, "multi_face_direction_bits"))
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
	switch strings.TrimPrefix(name, "minecraft:") {
	case "fire", "soul_fire":
		return SelectionUnmoved
	case "vine":
		if num(s, "vine_direction_bits") == 0 {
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
func doublePlant(short string) bool {
	switch short {
	case "sunflower", "lilac", "tall_grass", "large_fern", "rose_bush", "peony", "pitcher_plant":
		return true
	}
	return false
}

// coralPlant reports the coral plants, live and dead (not their blocks or fans).
func coralPlant(short string) bool {
	switch strings.TrimPrefix(short, "dead_") {
	case "tube_coral", "brain_coral", "bubble_coral", "fire_coral", "horn_coral":
		return true
	}
	return false
}

// pitcherCropSelection is a pitcher crop's by growth (0 to 4) and half (upper_block_bit).
func pitcherCropSelection(s map[string]any) []Box {
	g := num(s, "growth")
	if num(s, "upper_block_bit") != 0 {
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

// coralWallFanSelection is a wall fan by coral_direction (0 to 3): the fan's box moved 0.2
// toward the wall it hangs on.
func coralWallFanSelection(s map[string]any) []Box {
	switch num(s, "coral_direction") {
	case 0:
		return []Box{{0.4, 0.3, 0.2, 1, 0.7, 0.8}}
	case 1:
		return []Box{{0, 0.3, 0.2, 0.6, 0.7, 0.8}}
	case 2:
		return []Box{{0.2, 0.3, 0.4, 0.8, 0.7, 1}}
	}
	return []Box{{0.2, 0.3, 0, 0.8, 0.7, 0.6}}
}

// vineSelection is a vine's outline by vine_direction_bits (south 1, west 2, north 4,
// east 8): a 1/16 slab against its one side, the full cube for two sides or more. With no
// side bit it is the full cube here and its neighbours decide (VineSelection).
func vineSelection(bits int) []Box {
	const thin = 0.0625
	switch bits & 15 {
	case 1:
		return []Box{{0, 0, 1 - thin, 1, 1, 1}}
	case 2:
		return []Box{{0, 0, 0, thin, 1, 1}}
	case 4:
		return []Box{{0, 0, 0, 1, 1, thin}}
	case 8:
		return []Box{{1 - thin, 0, 0, 1, 1, 1}}
	}
	return []Box{fullSelection}
}

// multiFaceFaceBoxes are the 1/16 slabs of a multi-face block (glow lichen, sculk vein) by
// multi_face_direction_bits bit: down, up, south, west, north, east.
var multiFaceFaceBoxes = [6]Box{
	{0, 0, 0, 1, 0.0625, 1}, {0, 0.9375, 0, 1, 1, 1}, {0, 0, 0.9375, 1, 1, 1},
	{0, 0, 0, 0.0625, 1, 1}, {0, 0, 0, 1, 1, 0.0625}, {0.9375, 0, 0, 1, 1, 1},
}

// multiFaceSelection is the box around the slabs of every face in bits; the full cube for
// none.
func multiFaceSelection(bits int) []Box {
	var out Box
	found := false
	for i, f := range multiFaceFaceBoxes {
		if bits&(1<<i) == 0 {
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
func bushSelected(short string) bool {
	switch short {
	case "dandelion", "poppy", "blue_orchid", "allium", "azure_bluet", "red_tulip", "orange_tulip", "white_tulip",
		"pink_tulip", "oxeye_daisy", "cornflower", "lily_of_the_valley", "deadbush":
		return true
	}
	return strings.HasSuffix(short, "_sapling") && short != "bamboo_sapling"
}

// isTorch reports the torches: wall-or-floor torches sharing the torch's outline (the
// copper, coloured and underwater torches are taken to share it too; their own outline code
// was not read).
func isTorch(short string) bool {
	switch short {
	case "torch", "soul_torch", "redstone_torch", "unlit_redstone_torch", "copper_torch", "underwater_torch":
		return true
	}
	return strings.HasPrefix(short, "colored_torch_")
}

// frameSelection is an item frame's: a 1/16 thick board on the face facing_direction names,
// inset by 1/8 on its other axes unless it holds a map or photo (item_frame_map_bit,
// item_frame_photo_bit). A facing past 5 is the whole inset cube.
func frameSelection(s map[string]any) []Box {
	a, b := float32(0.125), float32(0.875)
	if num(s, "item_frame_map_bit") != 0 || num(s, "item_frame_photo_bit") != 0 {
		a, b = 0, 1
	}
	const thin = 0.0625
	switch num(s, "facing_direction") {
	case 0:
		return []Box{{a, 1 - thin, a, b, 1, b}}
	case 1:
		return []Box{{a, 0, a, b, thin, b}}
	case 2:
		return []Box{{a, a, 1 - thin, b, b, 1}}
	case 3:
		return []Box{{a, a, 0, b, b, thin}}
	case 4:
		return []Box{{1 - thin, a, a, 1, b, b}}
	case 5:
		return []Box{{0, a, a, thin, b, b}}
	}
	return []Box{{a, a, a, b, b, b}}
}

// wallSignSelection is a wall sign's board against the side facing_direction (2 to 5) faces
// away from; any other facing is the whole block.
func wallSignSelection(s map[string]any) []Box {
	const lo, hi, d = 0.28125, 0.78125, 0.125
	switch num(s, "facing_direction") {
	case 2:
		return []Box{{0, lo, 1 - d, 1, hi, 1}}
	case 3:
		return []Box{{0, lo, 0, 1, hi, d}}
	case 4:
		return []Box{{1 - d, lo, 0, 1, hi, 1}}
	case 5:
		return []Box{{0, lo, 0, d, hi, 1}}
	}
	return []Box{{0, 0, 0, 1, 1, 1}}
}

// hangingSignSelection is a hanging sign's: a full-height board through the middle, across x
// for facing_direction 4 and 5, across z for the rest; hanging and attachment do not matter.
func hangingSignSelection(s map[string]any) []Box {
	if f := num(s, "facing_direction"); f == 4 || f == 5 {
		return []Box{{0.375, 0, 0, 0.625, 1, 1}}
	}
	return []Box{{0, 0, 0.375, 1, 1, 0.625}}
}

// wallBannerSelection is a wall banner's cloth against the side facing_direction (2 to 5)
// faces away from; any other facing has none.
func wallBannerSelection(s map[string]any) []Box {
	const hi, d = 0.78125, 0.125
	switch num(s, "facing_direction") {
	case 2:
		return []Box{{0, 0, 1 - d, 1, hi, 1}}
	case 3:
		return []Box{{0, 0, 0, 1, hi, d}}
	case 4:
		return []Box{{1 - d, 0, 0, 1, hi, 1}}
	case 5:
		return []Box{{0, 0, 0, d, hi, 1}}
	}
	return nil
}

// buttonSelection is a button 6/16 wide and 4/16 high on the face facing_direction names,
// 2/16 deep, 1/16 while pressed (button_pressed_bit); a facing past 5 has none.
func buttonSelection(s map[string]any) []Box {
	d := float32(0.125)
	if num(s, "button_pressed_bit") != 0 {
		d = 0.0625
	}
	switch num(s, "facing_direction") {
	case 0:
		return []Box{{0.3125, 1 - d, 0.375, 0.6875, 1, 0.625}}
	case 1:
		return []Box{{0.3125, 0, 0.375, 0.6875, d, 0.625}}
	case 2:
		return []Box{{0.3125, 0.375, 1 - d, 0.6875, 0.625, 1}}
	case 3:
		return []Box{{0.3125, 0.375, 0, 0.6875, 0.625, d}}
	case 4:
		return []Box{{1 - d, 0.375, 0.3125, 1, 0.625, 0.6875}}
	case 5:
		return []Box{{0, 0.375, 0.3125, d, 0.625, 0.6875}}
	}
	return nil
}

// leverDirections are lever_direction's values in BDS's order.
var leverDirections = []string{"down_east_west", "east", "west", "south", "north", "up_north_south", "up_east_west", "down_north_south"}

// leverSelection is a lever's base and handle by lever_direction; on or off does not matter.
func leverSelection(s map[string]any) []Box {
	switch enum(s, "lever_direction", leverDirections) {
	case 0, 7:
		return []Box{{0.25, 0.4, 0.25, 0.75, 1, 0.75}}
	case 1:
		return []Box{{0, 0.25, 0.3125, 0.375, 0.75, 0.6875}}
	case 2:
		return []Box{{0.625, 0.25, 0.3125, 1, 0.75, 0.6875}}
	case 3:
		return []Box{{0.3125, 0.25, 0, 0.6875, 0.75, 0.375}}
	case 4:
		return []Box{{0.3125, 0.25, 0.625, 0.6875, 0.75, 1}}
	}
	return []Box{{0.25, 0, 0.25, 0.75, 0.6, 0.75}}
}

// torchFacings are torch_facing_direction's values in BDS's order.
var torchFacings = []string{"unknown", "west", "east", "north", "south", "top"}

// torchSelection is a torch leaning off the wall its torch_facing_direction leans away from,
// or standing (top, unknown).
func torchSelection(s map[string]any) []Box {
	switch enum(s, "torch_facing_direction", torchFacings) {
	case 1:
		return []Box{{0, 0.2, 0.35, 0.3, 0.8, 0.65}}
	case 2:
		return []Box{{0.7, 0.2, 0.35, 1, 0.8, 0.65}}
	case 3:
		return []Box{{0.35, 0.2, 0, 0.65, 0.8, 0.3}}
	case 4:
		return []Box{{0.35, 0.2, 0.7, 0.65, 0.8, 1}}
	}
	return []Box{{0.4, 0, 0.4, 0.6, 0.6, 0.6}}
}

// tripwireSelection is a tripwire's thin layer: low on the ground, half a block when
// suspended and not attached, a raised strip when suspended and attached.
func tripwireSelection(s map[string]any) []Box {
	switch {
	case num(s, "suspended_bit") == 0:
		return []Box{{0, 0, 0, 1, 0.09375, 1}}
	case num(s, "attached_bit") == 0:
		return []Box{{0, 0, 0, 1, 0.5, 1}}
	}
	return []Box{{0, 0.0625, 0, 1, 0.15625, 1}}
}

// tripwireHookSelection is a tripwire hook on its wall, by direction (0 to 3).
func tripwireHookSelection(s map[string]any) []Box {
	switch num(s, "direction") {
	case 0:
		return []Box{{0.375, 0.0625, 0, 0.625, 0.5625, 0.375}}
	case 1:
		return []Box{{0.625, 0.0625, 0.375, 1, 0.5625, 0.625}}
	case 2:
		return []Box{{0, 0.0625, 0.375, 0.375, 0.5625, 0.625}}
	}
	return []Box{{0.375, 0.0625, 0.625, 0.625, 0.5625, 1}}
}

// cropSelection is a crop's whole-block-wide box h high.
func cropSelection(h float32) []Box { return []Box{{0, 0, 0, 1, h, 1}} }
