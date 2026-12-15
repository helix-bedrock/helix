package mob

import (
	"strings"

	"github.com/helix-bedrock/entity/path"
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
	"bamboo_sapling":               outlineBushy,
	"short_grass":                  outlineBushy,
	"fern":                         outlineBushy,
	"deadbush":                     {0.1, 0, 0.1, 0.9, 1, 0.9},
	"brown_mushroom":               {0.3, 0, 0.3, 0.7, 0.4, 0.7},
	"red_mushroom":                 {0.3, 0, 0.3, 0.7, 0.4, 0.7},
	"crimson_fungus":               outlineFungus,
	"warped_fungus":                outlineFungus,
	"reeds":                        {0.125, 0, 0.125, 0.875, 1, 0.875},
	"turtle_egg":                   {0.2, 0, 0.2, 0.8, 0.45, 0.8},
	"waterlily":                    {0.0625, 0, 0.0625, 0.9375, 0.09375, 0.9375},
	"spore_blossom":                {0.15, 0.75, 0.15, 0.85, 1, 0.85},
	"hanging_roots":                {0.15, 0.7, 0.15, 0.85, 1, 0.85},
	"cave_vines":                   {0.0625, 0, 0.0625, 0.9375, 1, 0.9375},
	"cave_vines_body_with_berries": {0.0625, 0, 0.0625, 0.9375, 1, 0.9375},
	"cave_vines_head_with_berries": {0.0625, 0, 0.0625, 0.9375, 1, 0.9375},
	"bush":                         {0, 0, 0, 1, 0.8, 1},
	"azalea":                       outlineFull,
	"flowering_azalea":             outlineFull,
	"firefly_bush":                 outlineFlower,
	"small_dripleaf_block":         outlineFull,
	"dandelion":                    outlineFlower,
	"poppy":                        outlineFlower,
	"blue_orchid":                  outlineFlower,
	"allium":                       outlineFlower,
	"azure_bluet":                  outlineFlower,
	"red_tulip":                    outlineFlower,
	"orange_tulip":                 outlineFlower,
	"white_tulip":                  outlineFlower,
	"pink_tulip":                   outlineFlower,
	"oxeye_daisy":                  outlineFlower,
	"cornflower":                   outlineFlower,
	"lily_of_the_valley":           outlineFlower,
}

// outlines are the outlines of block id at p: its collision boxes when it has no outline here.
// What it returns is good until the mob's next call.
func (v *view) outlines(p path.Pos, id uint32) []outline {
	name := strings.TrimPrefix(v.blocks.reg.Name(id), "minecraft:")
	o, ok := fixedOutlines[name]
	if !ok {
		o, ok = stateOutline(name, v.blocks.reg.States(id))
	}
	if ok {
		if r, has := registry.RandomOffsetOf(v.blocks.reg.Name(id)); has {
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
	growth := stateNum(s, "growth")
	switch name {
	case "wheat":
		return cropOutline(min(growth+1, 8) / 8), true
	case "carrots":
		return cropOutline(min(growth+1, 8) / 7 * 0.7), true
	case "potatoes", "beetroot":
		return cropOutline(min(growth+1, 8) / 7 * 0.6), true
	case "melon_stem", "pumpkin_stem":
		return stemOutline(growth, int(stateNum(s, "facing_direction"))), true
	case "snow_layer":
		return cropOutline((stateNum(s, "height") + 1) * 0.125), true
	case "sweet_berry_bush":
		if growth > 0 {
			return outline{0.1, 0, 0.1, 0.9, 1, 0.9}, true
		}
		return outline{0.3, 0, 0.3, 0.7, 0.5, 0.7}, true
	case "vine":
		return vineOutline(int(stateNum(s, "vine_direction_bits"))), true
	case "bamboo":
		if s[statename.BambooStalkThickness] == "thick" {
			return outline{0.5, 0, 0.5, 0.6875, 1, 0.6875}, true
		}
		return outline{0.5, 0, 0.5, 0.625, 1, 0.625}, true
	case "big_dripleaf":
		return dripleafOutline(s), true
	case "pale_hanging_moss":
		if stateNum(s, "tip") != 0 {
			return outline{0, 0.125, 0, 1, 1, 1}, true
		}
		return outlineFull, true
	case "sunflower", "lilac", "tall_grass", "large_fern", "rose_bush", "peony":
		if stateNum(s, "upper_block_bit") != 0 {
			return outline{0.3, 0, 0.3, 0.7, 0.6, 0.7}, true
		}
		return outlineTall, true
	}
	if strings.HasSuffix(name, "_sapling") {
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
	if stateNum(s, "big_dripleaf_head") != 0 {
		return outline{0, 0, 0, 1, 0.9375, 1}
	}
	switch s[statename.CardinalDirection] {
	case "south":
		return outline{0.3125, 0, 0.125, 0.6875, 1, 0.5}
	case "west":
		return outline{0.5, 0, 0.3125, 0.875, 1, 0.6875}
	case "east":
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
