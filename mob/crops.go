package mob

import (
	"slices"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/world"
)

// The blocks minecraft:grows_crop grows, matching BDS 1.26.60: those tagged as crops, and cave
// vines.
const (
	cropTag        = "minecraft:crop"
	cropGrowth     = "growth"
	cropGrowthLast = 6 // a crop past this growth is left alone and uses no charge
)

var caveVineNames = []string{"minecraft:cave_vines", "minecraft:cave_vines_body_with_berries", "minecraft:cave_vines_head_with_berries"}

// CropEnv is the engine's side of growing crops. Runs: Apply.
type CropEnv interface {
	// GrowCrop grows the crop at p a step, sent by the mob.
	GrowCrop(r *world.Region, p behavior.Pos, by *Mob)
}

// crops answers the state components' minecraft:grows_crop at think time; the growth itself
// runs at Apply.
type crops struct{ m *Mob }

// IsCrop reports that the block at p carries the crop tag or is a cave vine.
func (c crops) IsCrop(p behavior.Pos) bool {
	m := c.m
	if m.v.r == nil {
		return false
	}
	b := m.v.block(p, 0)
	reg := m.rt.Blocks.reg
	return slices.Contains(reg.Tags(b), cropTag) || slices.Contains(caveVineNames, reg.Name(b))
}

// GrowCrop queues the growth. A cave vine always takes it; a crop only up to its last growth.
func (c crops) GrowCrop(p behavior.Pos) bool {
	m := c.m
	if m.v.r == nil {
		return false
	}
	b := m.v.block(p, 0)
	reg := m.rt.Blocks.reg
	if !slices.Contains(caveVineNames, reg.Name(b)) {
		if g, _ := reg.States(b)[cropGrowth].(int32); g > cropGrowthLast {
			return false
		}
	}
	m.do(op{kind: opGrowCrop, pos: p})
	return true
}
