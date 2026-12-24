package mob

import (
	"slices"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
)

// raid_garden's and lay_egg's hooks (behavior.GardenRaider, behavior.EggLayer). BDS 1.26.60's
// raid_garden fires the block event minecraft:on_raided on the block
// above the target as the mob, then posts the eat game event at the mob's attach point 8.
// Only crops, sweet berry bushes and cave vines with berries answer it (GardenEnv).

// GardenEnv is what an engine whose blocks answer raid_garden implements on its Env.
type GardenEnv interface {
	// RaidBlock is minecraft:on_raided on the block at p, raided by the mob with the ID.
	RaidBlock(r *world.Region, p behavior.Pos, by behavior.ID)
}

// MatchesBlock implements behavior.BlockMatcher.
func (m *Mob) MatchesBlock(p behavior.Pos, descriptors []string) bool {
	return m.blockMatches(p, descriptors)
}

// RaidBlock implements behavior.GardenRaider: the block event runs at Apply. The eat game
// event is not posted: Helix's game events come from players only.
func (m *Mob) RaidBlock(p behavior.Pos) { m.do(op{kind: opRaidBlock, pos: p}) }

// ProbePath implements behavior.PathProber: the navigation's createPath to the point,
// made and not followed.
func (m *Mob) ProbePath(to behavior.Vec3) (behavior.PathProbe, bool) {
	if m.nv == nil {
		return behavior.PathProbe{}, false
	}
	nm := m.navMob()
	p := m.nv.CreatePath(&nm, pathfinder{m}, path.Pos{X: floor32(to.X), Y: floor32(to.Y), Z: floor32(to.Z)})
	if p == nil {
		return behavior.PathProbe{}, false
	}
	pr := behavior.PathProbe{Nodes: len(p.Points), Status: p.Status}
	if n := len(p.Points); n > 0 {
		pr.End = p.Points[n-1].Pos
	}
	return pr, true
}

// The blocks minecraft:grows_crop grows, matching BDS 1.26.60: those tagged as crops, and cave
// vines.
const (
	cropTag        = "minecraft:crop"
	cropGrowthLast = 6 // a crop past this growth is left alone and uses no charge
)

var caveVineNames = []string{blockname.CaveVines, blockname.CaveVinesBodyWithBerries, blockname.CaveVinesHeadWithBerries}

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
		if g, _ := reg.States(b)[statename.Growth].(int32); g > cropGrowthLast {
			return false
		}
	}
	m.do(op{kind: opGrowCrop, pos: p})
	return true
}
