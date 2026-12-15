package registry

import "strings"

// Selection (outline) shapes: the box a player's look meets and the client outlines, for the
// blocks that have no collision box. BDS's outline is the block's visual shape for its state,
// with no random offset. Values matched against BDS (helix-memory research note
// block-selection-shapes-1.26.70, read in BDS 1.21.3; the 1.26.70 constants are still to be
// checked). Blocks not covered here have no selection shape in the registry yet: double
// plants (their lower half's box and their own position offset were not read), wheat (its
// height reads above a block at full growth), tall grass, ferns, mushrooms, roots, fungi,
// wither roses, torchflowers, eyeblossoms, redstone wire, cobwebs, vines, glow lichen, coral,
// sea pickles, small dripleaf, kelp, seagrass, fire, portals and nether wart.

// selectionOf is the selection shape of the named block in the state, nil for a block with
// none known (its collision boxes, if any, are then what a look meets).
func selectionOf(name string, s map[string]any) []Box {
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
	}
	return nil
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
