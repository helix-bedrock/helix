package registry

import (
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/world/cube"
)

// More of BDS 1.26.60's block shape rules (see collision.go). Each box is
// min x, y, z, then max x, y, z inside the block.

// moreRule returns the rules of collision_more.go by name.
func moreRule(rule data.ShapeRule) func(name string, s map[string]any) []Box {
	switch rule {
	case data.ShapeTrapdoor:
		return trapdoorShape
	case data.ShapeCandle:
		return candleShape
	case data.ShapeShelf:
		return shelfShape
	case data.ShapeHangingSign:
		return hangingSignShape
	case data.ShapeLantern:
		return lanternShape
	case data.ShapeChain:
		return chainShape
	case data.ShapeRod:
		return rodShape
	case data.ShapeSkull:
		return skullShape
	case data.ShapeAmethyst:
		return amethystShape
	case data.ShapeAnvil:
		return anvilShape
	case data.ShapeDripstone:
		return dripstoneShape
	case data.ShapeSnowLayer:
		return snowLayerShape
	case data.ShapePitcherCrop:
		return pitcherCropShape
	case data.ShapeBamboo:
		return bambooShape
	case data.ShapeComposter:
		return composterShape
	case data.ShapeChorusPlant:
		return chorusPlantShape
	case data.ShapeBigDripleaf:
		return bigDripleafShape
	case data.ShapePaleMossCarpet:
		return paleMossCarpetShape
	case data.ShapeEndPortalFrame:
		return endPortalFrameShape
	case data.ShapeCocoa:
		return cocoaShape
	case data.ShapeHopper:
		return hopperShape
	case data.ShapeBell:
		return bellShape
	case data.ShapeCake:
		return cakeShape
	case data.ShapeCauldron:
		return cauldronShape
	case data.ShapeBrewingStand:
		return brewingStandShape
	case data.ShapeGrindstone:
		return grindstoneShape
	case data.ShapeLadder:
		return ladderShape
	}
	return nil
}

// trapdoorThin is the thickness of trapdoors and door panels in BDS.
const trapdoorThin = 0.1825

// trapdoorShape: closed, a thin slab at the bottom or, upside down, the
// top; open, a panel at the side its direction says.
func trapdoorShape(_ string, s map[string]any) []Box {
	if num(s, statename.OpenBit) == 0 {
		if num(s, statename.UpsideDownBit) != 0 {
			return []Box{{0, 1 - trapdoorThin, 0, 1, 1, 1}}
		}
		return []Box{{0, 0, 0, 1, trapdoorThin, 1}}
	}
	switch eastFirst(s, statename.Direction) {
	case direction.West:
		return []Box{{1 - trapdoorThin, 0, 0, 1, 1, 1}}
	case direction.South:
		return []Box{{0, 0, 0, 1, 1, trapdoorThin}}
	case direction.North:
		return []Box{{0, 0, 1 - trapdoorThin, 1, 1, 1}}
	}
	return []Box{{0, 0, 0, trapdoorThin, 1, 1}}
}

// candleShape is the box around one to four candles.
func candleShape(_ string, s map[string]any) []Box {
	boxes := [4]Box{
		{0.4375, 0, 0.4375, 0.5625, 0.375, 0.5625},
		{0.3125, 0, 0.4375, 0.6875, 0.375, 0.625},
		{0.3125, 0, 0.375, 0.625, 0.375, 0.6875},
		{0.3125, 0, 0.3125, 0.6875, 0.375, 0.625},
	}
	return []Box{boxes[num(s, statename.Candles)&3]}
}

// shelfShape is a board 5/16 deep against the side opposite its facing.
func shelfShape(_ string, s map[string]any) []Box {
	const depth = 0.3125
	switch cardinalOf(s) {
	case direction.West:
		return []Box{{1 - depth, 0, 0, 1, 1, 1}}
	case direction.North:
		return []Box{{0, 0, 1 - depth, 1, 1, 1}}
	case direction.East:
		return []Box{{0, 0, 0, depth, 1, 1}}
	}
	return []Box{{0, 0, 0, 1, 1, depth}}
}

// hangingSignShape: nothing for a sign hanging under a block, else the bar
// along the top of the sign.
func hangingSignShape(_ string, s map[string]any) []Box {
	if num(s, statename.Hanging) != 0 {
		return nil
	}
	if f := facing(s); f == cube.FaceNorth || f == cube.FaceSouth {
		return []Box{{0, 0.875, 0.375, 1, 1, 0.625}}
	}
	return []Box{{0.375, 0.875, 0, 0.625, 1, 1}}
}

// lanternShape: standing, or hanging an eighth lower from the block above.
func lanternShape(_ string, s map[string]any) []Box {
	if num(s, statename.Hanging) != 0 {
		return []Box{{0.3125, 0.125, 0.3125, 0.6875, 0.625, 0.6875}}
	}
	return []Box{{0.3125, 0, 0.3125, 0.6875, 0.5, 0.6875}}
}

// chainShape is a 3/16 thick bar along its axis.
func chainShape(_ string, s map[string]any) []Box {
	const lo, hi = 0.40625, 0.59375
	switch text(s, statename.PillarAxis) {
	case statename.ValueX:
		return []Box{{0, lo, lo, 1, hi, hi}}
	case statename.ValueZ:
		return []Box{{lo, lo, 0, hi, hi, 1}}
	}
	return []Box{{lo, 0, lo, hi, 1, hi}}
}

// rodShape is a quarter-block thick rod along its facing's axis (end rods
// and lightning rods).
func rodShape(_ string, s map[string]any) []Box {
	switch facing(s) {
	case cube.FaceNorth, cube.FaceSouth:
		return []Box{{0.375, 0.375, 0, 0.625, 0.625, 1}}
	case cube.FaceWest, cube.FaceEast:
		return []Box{{0, 0.375, 0.375, 1, 0.625, 0.625}}
	}
	return []Box{{0.375, 0, 0.375, 0.625, 1, 0.625}}
}

// skullShape: on the floor, or on a wall at the side its facing says.
func skullShape(_ string, s map[string]any) []Box {
	switch facing(s) {
	case cube.FaceNorth:
		return []Box{{0.25, 0.25, 0.5, 0.75, 0.75, 1}}
	case cube.FaceSouth:
		return []Box{{0.25, 0.25, 0, 0.75, 0.75, 0.5}}
	case cube.FaceWest:
		return []Box{{0.5, 0.25, 0.25, 1, 0.75, 0.75}}
	case cube.FaceEast:
		return []Box{{0, 0.25, 0.25, 0.5, 0.75, 0.75}}
	}
	return []Box{{0.25, 0, 0.25, 0.75, 0.5, 0.75}}
}

// amethystSize is each amethyst bud's height and inset, in sixteenths, as
// BDS sets them on the block type.
func amethystSize(name string) (h, w float32) {
	switch name {
	case blockname.SmallAmethystBud:
		return 3, 4
	case blockname.MediumAmethystBud:
		return 4, 3
	case blockname.LargeAmethystBud:
		return 5, 3
	}
	return 7, 3 // amethyst_cluster, ice_crystal
}

// amethystShape grows from the face it is attached to.
func amethystShape(name string, s map[string]any) []Box {
	h, w := amethystSize(name)
	h, w = h/16, w/16
	lo, hi := w, 1-w
	switch text(s, statename.BlockFace) {
	case statename.ValueUp:
		return []Box{{lo, 0, lo, hi, h, hi}}
	case statename.ValueNorth:
		return []Box{{lo, lo, 1 - h, hi, hi, 1}}
	case statename.ValueSouth:
		return []Box{{lo, lo, 0, hi, hi, h}}
	case statename.ValueWest:
		return []Box{{1 - h, lo, lo, 1, hi, hi}}
	case statename.ValueEast:
		return []Box{{0, lo, lo, h, hi, hi}}
	}
	return []Box{{lo, 1 - h, lo, hi, 1, hi}}
}

// anvilShape is the anvil's full-height body along its facing.
func anvilShape(_ string, s map[string]any) []Box {
	if !cardinalOf(s).FacesZ() {
		return []Box{{0, 0, 0.125, 1, 1, 0.875}}
	}
	return []Box{{0.125, 0, 0, 0.875, 1, 1}}
}

// dripstoneShape is a column, thinner toward the tip; a tip is shorter.
// The block's random offset moves it (ShiftedBoxes).
func dripstoneShape(_ string, s map[string]any) []Box {
	switch text(s, statename.DripstoneThickness) {
	case statename.ValueTip:
		if num(s, statename.Hanging) != 0 {
			return []Box{{0.3125, 0.3125, 0.3125, 0.6875, 1, 0.6875}}
		}
		return []Box{{0.3125, 0, 0.3125, 0.6875, 0.6875, 0.6875}}
	case statename.ValueFrustum:
		return []Box{{0.25, 0, 0.25, 0.75, 1, 0.75}}
	case statename.ValueMiddle:
		return []Box{{0.1875, 0, 0.1875, 0.8125, 1, 0.8125}}
	case statename.ValueBase:
		return []Box{{0.125, 0, 0.125, 0.875, 1, 0.875}}
	}
	return []Box{{0.3125, 0, 0.3125, 0.6875, 1, 0.6875}}
}

// snowLayerShape is the shape mobs and players get in BDS 1.26.60: an eighth of a block per
// height step, none at height 0, 0.875 at the top (TopSnowBlock's collision shape with the
// block type's per-layer switch on, which it is in 1.26.60; checked with the component
// oracle). The older rule (half a block from height 3, whole at 7) is what BDS does with the
// switch off. Not ported: BDS gives items and projectiles one step more, rabbits and polar
// bears the same, paintings none.
func snowLayerShape(_ string, s map[string]any) []Box {
	if h := num(s, statename.Height); h > 0 {
		return []Box{{0, 0, 0, 1, float32(h) * 0.125, 1}}
	}
	return nil
}

// pitcherCropShape: the lower half only, bigger once it grows.
func pitcherCropShape(_ string, s map[string]any) []Box {
	if num(s, statename.UpperBlockBit) != 0 {
		return nil
	}
	if num(s, statename.Growth) <= 0 {
		return []Box{{0.3125, -0.0625, 0.3125, 0.6875, 0.1875, 0.6875}}
	}
	return []Box{{0.1875, -0.0625, 0.1875, 0.8125, 0.3125, 0.8125}}
}

// bambooShape is the stalk, which the block's random offset moves (ShiftedBoxes).
func bambooShape(_ string, s map[string]any) []Box {
	if s[statename.BambooStalkThickness] == statename.ValueThick {
		return []Box{{0.5, 0, 0.5, 0.6875, 1, 0.6875}}
	}
	return []Box{{0.5, 0, 0.5, 0.625, 1, 0.625}}
}

// walls returns the four walls of an open-topped block, an eighth thick.
func walls() []Box {
	return []Box{
		{0, 0, 0, 0.125, 1, 1},
		{0, 0, 0, 1, 1, 0.125},
		{0.875, 0, 0, 1, 1, 1},
		{0, 0, 0.875, 1, 1, 1},
	}
}

// composterShape is the floor, at the height of the compost, and walls.
func composterShape(_ string, s map[string]any) []Box {
	var floor float32 = 0.125
	switch l := num(s, statename.ComposterFillLevel); {
	case l >= 8:
		floor = 0.9375
	case l > 0:
		floor = float32(2*l+1) / 16
	}
	return append([]Box{{0, 0, 0, 1, floor, 1}}, walls()...)
}

// cauldronShape is the floor and the walls.
func cauldronShape(string, map[string]any) []Box {
	return append([]Box{{0, 0, 0, 1, 0.3125, 1}}, walls()...)
}

// hopperShape is the bowl's floor and rim, then the funnel.
func hopperShape(string, map[string]any) []Box {
	return []Box{
		{0, 0.625, 0, 1, 0.6875, 1},
		{0, 0.6875, 0, 0.125, 1, 1},
		{0.875, 0.6875, 0, 1, 1, 1},
		{0.125, 0.6875, 0, 0.875, 1, 0.125},
		{0.125, 0.6875, 0.875, 0.875, 1, 1},
		{0.25, 0.25, 0.25, 0.75, 0.625, 0.75},
	}
}

// brewingStandShape is the rod, then the base.
func brewingStandShape(string, map[string]any) []Box {
	return []Box{{0.4375, 0, 0.4375, 0.5625, 0.875, 0.5625}, {0, 0, 0, 1, 0.125, 1}}
}

// endPortalFrameShape is the frame and, with an eye, the eye.
func endPortalFrameShape(_ string, s map[string]any) []Box {
	boxes := []Box{{0, 0, 0, 1, 0.8125, 1}}
	if num(s, statename.EndPortalEyeBit) != 0 {
		boxes = append(boxes, Box{0.3125, 0.8125, 0.3125, 0.6875, 1, 0.6875})
	}
	return boxes
}

// chorusPlantShape is the middle, reaching each connected side.
func chorusPlantShape(_ string, s map[string]any) []Box {
	b := Box{0.125, 0.125, 0.125, 0.875, 0.875, 0.875}
	if num(s, statename.ConnectionWest) != 0 {
		b[0] = 0
	}
	if num(s, statename.ConnectionDown) != 0 {
		b[1] = 0
	}
	if num(s, statename.ConnectionNorth) != 0 {
		b[2] = 0
	}
	if num(s, statename.ConnectionEast) != 0 {
		b[3] = 1
	}
	if num(s, statename.ConnectionUp) != 0 {
		b[4] = 1
	}
	if num(s, statename.ConnectionSouth) != 0 {
		b[5] = 1
	}
	return []Box{b}
}

// bigDripleafShape is the leaf of a head, lower as it tilts, and nothing
// once fully tilted or for the stem. BDS gives projectiles a full block.
func bigDripleafShape(_ string, s map[string]any) []Box {
	if num(s, statename.BigDripleafHead) == 0 {
		return nil
	}
	switch text(s, statename.BigDripleafTilt) {
	case statename.ValuePartialTilt:
		return []Box{{0, 0.6875, 0, 1, 0.8125, 1}}
	case statename.ValueFullTilt:
		return nil
	}
	return []Box{{0, 0.6875, 0, 1, 0.9375, 1}}
}

// paleMossCarpetShape: the bottom carpet is a sixteenth high, the upper
// part has nothing.
func paleMossCarpetShape(_ string, s map[string]any) []Box {
	if num(s, statename.UpperBlockBit) != 0 {
		return nil
	}
	return []Box{{0, 0, 0, 1, 0.0625, 1}}
}

// cocoaShape is the pod, bigger with age, on the side of the log its
// direction faces.
func cocoaShape(_ string, s map[string]any) []Box {
	age := float32(num(s, statename.Age))
	size, height := 2*age+4, 2*age+5
	half := size / 2
	y0 := (12 - height) / 16
	mid0, mid1 := (8-half)/16, (8+half)/16
	switch directionOf(s) {
	case direction.West:
		return []Box{{0.0625, y0, mid0, (size + 1) / 16, 0.75, mid1}}
	case direction.North:
		return []Box{{mid0, y0, 0.0625, mid1, 0.75, (size + 1) / 16}}
	case direction.East:
		return []Box{{(15 - size) / 16, y0, mid0, 0.9375, 0.75, mid1}}
	}
	return []Box{{mid0, y0, (15 - size) / 16, mid1, 0.75, 0.9375}}
}

// bellOnWall is a bell on the wall behind it, by its direction.
var bellOnWall = [4]Box{
	direction.South: {0.25, 0.25, 0, 0.75, 0.9375, 0.8125},
	direction.West:  {0.1875, 0.25, 0.25, 1, 0.9375, 0.75},
	direction.North: {0.25, 0.25, 0.1875, 0.75, 0.9375, 1},
	direction.East:  {0, 0.25, 0.25, 0.8125, 0.9375, 0.75},
}

// bellShape: on the floor, hanging, on one wall or between two.
func bellShape(_ string, s map[string]any) []Box {
	dir := directionOf(s)
	across := dir.FacesZ()
	switch text(s, statename.Attachment) {
	case statename.ValueHanging:
		return []Box{{0.25, 0.25, 0.25, 0.75, 1, 0.75}}
	case statename.ValueSide:
		return []Box{bellOnWall[dir]}
	case statename.ValueMultiple:
		if across {
			return []Box{{0.25, 0.25, 0, 0.75, 1, 1}}
		}
		return []Box{{0, 0.25, 0.25, 1, 1, 0.75}}
	}
	if across {
		return []Box{{0, 0, 0.25, 1, 0.8125, 0.75}}
	}
	return []Box{{0.25, 0, 0, 0.75, 0.8125, 1}}
}

// cakeShape is the cake less its bites.
func cakeShape(_ string, s map[string]any) []Box {
	return []Box{{float32(2*num(s, statename.BiteCounter)+1) / 16, 0, 0.0625, 0.9375, 0.5, 0.9375}}
}

// grindstoneShape: on a wall, along its direction; otherwise standing or
// hanging, the same upright shape.
func grindstoneShape(_ string, s map[string]any) []Box {
	if text(s, statename.Attachment) != statename.ValueSide {
		return []Box{{0.125, 0, 0.125, 0.875, 1, 0.875}}
	}
	if directionOf(s).FacesZ() {
		return []Box{{0.125, 0.125, 0, 0.875, 0.875, 1}}
	}
	return []Box{{0, 0.125, 0.125, 1, 0.875, 0.875}}
}

// ladderShape is a thin panel against the wall its facing points away
// from; ladders cannot face up or down, which has no box.
func ladderShape(_ string, s map[string]any) []Box {
	switch facing(s) {
	case cube.FaceNorth:
		return []Box{{0, 0, 0.8125, 1, 1, 1}}
	case cube.FaceSouth:
		return []Box{{0, 0, 0, 1, 1, 0.1875}}
	case cube.FaceWest:
		return []Box{{0.8125, 0, 0, 1, 1, 1}}
	case cube.FaceEast:
		return []Box{{0, 0, 0, 0.1875, 1, 1}}
	}
	return nil
}
