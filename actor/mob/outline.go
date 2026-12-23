package mob

import (
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/cube"
)

// The outlines (BDS 1.26.60's visual shapes) of the blocks minecraft:break_blocks names; most of
// them have no collision. registry.RandomOffset moves some.

var (
	outlineFull     = outline{0, 0, 0, 1, 1, 1}
	outlineFlower   = outline{0.15, 0, 0.15, 0.7, 0.6, 0.7}
	outlineBushy    = outline{0.1, 0, 0.1, 0.9, 0.8, 0.9}
	outlineTall     = outline{0.3, 0, 0.3, 0.7, 1, 0.7}
	outlineFungus   = outline{0.27, 0, 0.27, 0.73, 0.58, 0.73}
	outlineStemWide = float32(0.375)
)

// fixedOutlines are the outlines that do not depend on the state.
var fixedOutlines = map[string]outline{
	blockname.BambooSapling:            outlineBushy,
	blockname.ShortGrass:               outlineBushy,
	blockname.Fern:                     outlineBushy,
	blockname.Deadbush:                 {0.1, 0, 0.1, 0.9, 1, 0.9},
	blockname.BrownMushroom:            {0.3, 0, 0.3, 0.7, 0.4, 0.7},
	blockname.RedMushroom:              {0.3, 0, 0.3, 0.7, 0.4, 0.7},
	blockname.CrimsonFungus:            outlineFungus,
	blockname.WarpedFungus:             outlineFungus,
	blockname.Reeds:                    {0.125, 0, 0.125, 0.875, 1, 0.875},
	blockname.TurtleEgg:                {0.2, 0, 0.2, 0.8, 0.45, 0.8},
	blockname.Waterlily:                {0.0625, 0, 0.0625, 0.9375, 0.09375, 0.9375},
	blockname.SporeBlossom:             {0.15, 0.75, 0.15, 0.85, 1, 0.85},
	blockname.HangingRoots:             {0.15, 0.7, 0.15, 0.85, 1, 0.85},
	blockname.CaveVines:                {0.0625, 0, 0.0625, 0.9375, 1, 0.9375},
	blockname.CaveVinesBodyWithBerries: {0.0625, 0, 0.0625, 0.9375, 1, 0.9375},
	blockname.CaveVinesHeadWithBerries: {0.0625, 0, 0.0625, 0.9375, 1, 0.9375},
	blockname.Bush:                     {0, 0, 0, 1, 0.8, 1},
	blockname.Azalea:                   outlineFull,
	blockname.FloweringAzalea:          outlineFull,
	blockname.FireflyBush:              outlineFlower,
	blockname.SmallDripleafBlock:       outlineFull,
	blockname.Dandelion:                outlineFlower,
	blockname.Poppy:                    outlineFlower,
	blockname.BlueOrchid:               outlineFlower,
	blockname.Allium:                   outlineFlower,
	blockname.AzureBluet:               outlineFlower,
	blockname.RedTulip:                 outlineFlower,
	blockname.OrangeTulip:              outlineFlower,
	blockname.WhiteTulip:               outlineFlower,
	blockname.PinkTulip:                outlineFlower,
	blockname.OxeyeDaisy:               outlineFlower,
	blockname.Cornflower:               outlineFlower,
	blockname.LilyOfTheValley:          outlineFlower,
}

// outlines are the outlines of block id at p: its collision boxes when it has no outline here.
// What it returns is good until the mob's next call.
func (v *view) outlines(p path.Pos, id uint32) []outline {
	name := v.blocks.reg.Name(id)
	o, ok := fixedOutlines[name]
	if !ok {
		o, ok = stateOutline(name, v.blocks.reg.States(id))
	}
	if ok {
		if r, has := registry.RandomOffsetOf(name); has {
			x, y, z := r.At(int(p.X), int(p.Z))
			o = outline{o[0] + x, o[1] + y, o[2] + z, o[3] + x, o[4] + y, o[5] + z}
		}
		v.m.outlineBuf[0] = o
		return v.m.outlineBuf[:]
	}
	if boxes := v.env.Boxes(v.r, cube.Pos{int(p.X), int(p.Y), int(p.Z)}, id); len(boxes) > 0 {
		out := make([]outline, 0, len(boxes))
		for _, b := range boxes {
			out = append(out, outline(b))
		}
		return out
	}
	v.m.outlineBuf[0] = outlineFull
	return v.m.outlineBuf[:]
}

// stateOutline are the outlines that depend on the state.
func stateOutline(name string, s map[string]any) (outline, bool) {
	growth := stateNum(s, statename.Growth)
	switch name {
	case blockname.Wheat:
		return cropOutline(min(growth+1, 8) / 8), true
	case blockname.Carrots:
		return cropOutline(min(growth+1, 8) / 7 * 0.7), true
	case blockname.Potatoes, blockname.Beetroot:
		return cropOutline(min(growth+1, 8) / 7 * 0.6), true
	case blockname.MelonStem, blockname.PumpkinStem:
		return stemOutline(growth, int(stateNum(s, statename.FacingDirection))), true
	case blockname.SnowLayer:
		return cropOutline((stateNum(s, statename.Height) + 1) * 0.125), true
	case blockname.SweetBerryBush:
		if growth > 0 {
			return outline{0.1, 0, 0.1, 0.9, 1, 0.9}, true
		}
		return outline{0.3, 0, 0.3, 0.7, 0.5, 0.7}, true
	case blockname.Vine:
		return vineOutline(int(stateNum(s, statename.VineDirectionBits))), true
	case blockname.Bamboo:
		if s[statename.BambooStalkThickness] == statename.ValueThick {
			return outline{0.5, 0, 0.5, 0.6875, 1, 0.6875}, true
		}
		return outline{0.5, 0, 0.5, 0.625, 1, 0.625}, true
	case blockname.BigDripleaf:
		return dripleafOutline(s), true
	case blockname.PaleHangingMoss:
		if stateNum(s, statename.Tip) != 0 {
			return outline{0, 0.125, 0, 1, 1, 1}, true
		}
		return outlineFull, true
	case blockname.Sunflower, blockname.Lilac, blockname.TallGrass, blockname.LargeFern, blockname.RoseBush, blockname.Peony:
		if stateNum(s, statename.UpperBlockBit) != 0 {
			return outline{0.3, 0, 0.3, 0.7, 0.6, 0.7}, true
		}
		return outlineTall, true
	}
	if blockfamily.Sapling.Has(name) {
		return outlineBushy, true
	}
	return outline{}, false
}

func cropOutline(height float32) outline { return outline{0, 0, 0, 1, height, 1} }

// stemOutline is a stem's: it grows with its age and reaches to the fruit on its facing side.
func stemOutline(growth float32, facing int) outline {
	o := outline{outlineStemWide, 0, outlineStemWide, 1 - outlineStemWide, (2*growth + 2) / 16, 1 - outlineStemWide}
	if facing != 0 {
		o[4] = 0.5625
	}
	switch facing {
	case 2:
		o[2] = 0
	case 3:
		o[5] = 1
	case 4:
		o[0] = 0
	case 5:
		o[3] = 1
	}
	return o
}

// vineOutline is the one box around every face a vine is on, the ceiling without any.
func vineOutline(bits int) outline {
	const thick = 0.0625
	faces := [4]outline{{0, 0, 1 - thick, 1, 1, 1}, {0, 0, 0, thick, 1, 1}, {0, 0, 0, 1, 1, thick}, {1 - thick, 0, 0, 1, 1, 1}}
	o, any := outline{0, 1 - thick, 0, 1, 1, 1}, false
	for i, f := range faces {
		if bits>>i&1 == 0 {
			continue
		}
		if !any {
			o, any = f, true
			continue
		}
		for k := range 3 {
			o[k], o[k+3] = min(o[k], f[k]), max(o[k+3], f[k+3])
		}
	}
	return o
}

// dripleafOutline is the leaf, or the stem below it by its direction.
func dripleafOutline(s map[string]any) outline {
	if stateNum(s, statename.BigDripleafHead) != 0 {
		return outline{0, 0, 0, 1, 0.9375, 1}
	}
	switch s[statename.CardinalDirection] {
	case statename.ValueSouth:
		return outline{0.3125, 0, 0.125, 0.6875, 1, 0.5}
	case statename.ValueWest:
		return outline{0.5, 0, 0.3125, 0.875, 1, 0.6875}
	case statename.ValueEast:
		return outline{0.125, 0, 0.3125, 0.5, 1, 0.6875}
	}
	return outline{0.3125, 0, 0.5, 0.6875, 1, 0.875}
}

// stateNum is a state's number, 0 without it.
func stateNum(s map[string]any, key string) float32 {
	switch v := s[key].(type) {
	case int32:
		return float32(v)
	case uint8:
		return float32(v)
	case int8:
		return float32(v)
	case int:
		return float32(v)
	case bool:
		if v {
			return 1
		}
	}
	return 0
}
