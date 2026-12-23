package farm

import (
	"maps"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Flowers, grass and the other foliage, from BDS 1.26.60: when a neighbour changes and the
// block can no longer stay, a tick 1 later destroys it with its drops. What each may stand
// on, read from the code and its lists at runtime:
//
//   - soil: BDS's plant soil list (dirt, grass, podzol, coarse dirt, mycelium,
//     rooted dirt, moss, pale moss, mud, muddy mangrove roots, farmland). Flowers
//     too; crimson and warped roots also on soul soil and nylium.
//   - wither rose: a flower's, or netherrack or soul sand.
//   - dead bush: soil, a block type tagged sand, hardened clay or terracotta.
//   - dry grass: sand, red sand, suspicious sand, hardened clay, terracotta or soil.
//   - azalea: clay or soil.
//   - double plants: the upper half needs its own block under it and soil two
//     down; the lower half its own block above and soil under it. So breaking either half
//     takes the other a tick later.
//   - flower beds (pink petals, wildflowers): no water or lava in the block and a block tagged
//     dirt under it. Leaf litter: no liquid in the block and a block whose top holds things.
//
//   - mushrooms: no liquid in the block and a block under it whose top
//     holds things (canProvideSupport, taken as the attach table's top face). Light only
//     matters to their spreading.
//   - lily pads: a water source under it, or ice.
//   - mangrove propagules: hanging ones mangrove leaves above, others soil or clay.
//   - sea pickles: a decorated pot or a block whose top holds things under it.
//   - cactus flowers: soil, cactus, or a block whose top holds things.
//
//   - coral fans: a block under them whose top holds things.
//   - wall coral fans and shelf mushrooms: the block behind them must
//     hold things on the face they point out of.
//
//   - seagrass: water in the block. Short seagrass needs a water source and a block whose top
//     holds things, not magma, soul sand or a fence; tall seagrass needs its other half, and the lower
//     half a block whose top holds things under it. It goes 2 ticks later, not 1.
//
// Coral dying out of water is in coral.go.
// Small dripleaf is in dripleaf.go.

// foliageRule is what a foliage block stands on.
type foliageRule uint8

const (
	ruleSoil foliageRule = iota
	ruleNetherFlower
	ruleWitherRose
	ruleDeadBush
	ruleDryGrass
	ruleAzalea
	ruleDouble
	ruleBed
	ruleMushroom
	// ruleLitter is leaf litter: a mushroom's hold, but it does not spread.
	ruleLitter
	ruleLily
	rulePropagule
	rulePickle
	ruleCactusFlower
	ruleCoralFan
	ruleWallFan
	ruleShelf
	ruleSeagrass
	ruleSpawn
	ruleCoral
	// ruleEyeblossom is a flower's soil; eyeblossom.go has what the time of day does.
	ruleEyeblossom
)

// ticks reports whether a foliage block of this rule does something in a random tick.
func (f foliageRule) ticks() bool {
	return f == ruleEyeblossom || f == rulePropagule || f == ruleMushroom
}

// foliageTick is the random tick of the foliage that has one.
func (t *Ticker) foliageTick(r *world.Region, pos cube.Pos, block uint32, s stateInfo) {
	switch foliageRule(s.crop) {
	case ruleEyeblossom:
		t.turnEyeblossom(r, pos, block)
	case rulePropagule:
		t.propaguleTick(r, pos, s)
	case ruleMushroom:
		t.mushroomTick(r, pos, block)
	}
}

// foliageRules are the foliage blocks by their rule.
var foliageRules = map[string]foliageRule{
	blockname.Dandelion: ruleSoil, blockname.Poppy: ruleSoil, blockname.BlueOrchid: ruleSoil,
	blockname.Allium: ruleSoil, blockname.AzureBluet: ruleSoil, blockname.RedTulip: ruleSoil,
	blockname.OrangeTulip: ruleSoil, blockname.WhiteTulip: ruleSoil, blockname.PinkTulip: ruleSoil,
	blockname.OxeyeDaisy: ruleSoil, blockname.Cornflower: ruleSoil, blockname.LilyOfTheValley: ruleSoil,
	blockname.OpenEyeblossom: ruleEyeblossom, blockname.ClosedEyeblossom: ruleEyeblossom,
	blockname.GoldenDandelion: ruleSoil, blockname.Torchflower: ruleSoil,
	blockname.ShortGrass: ruleSoil, blockname.Fern: ruleSoil, blockname.Bush: ruleSoil,
	blockname.RedShrub: ruleSoil, blockname.FireflyBush: ruleSoil,
	blockname.CrimsonRoots: ruleNetherFlower, blockname.WarpedRoots: ruleNetherFlower,
	blockname.NetherSprouts: ruleNetherFlower, blockname.CrimsonFungus: ruleNetherFlower, blockname.WarpedFungus: ruleNetherFlower,
	blockname.FrogSpawn:     ruleSpawn,
	blockname.WitherRose:    ruleWitherRose,
	blockname.Deadbush:      ruleDeadBush,
	blockname.ShortDryGrass: ruleDryGrass, blockname.TallDryGrass: ruleDryGrass,
	blockname.Azalea: ruleAzalea, blockname.FloweringAzalea: ruleAzalea,
	blockname.Sunflower: ruleDouble, blockname.Lilac: ruleDouble, blockname.RoseBush: ruleDouble,
	blockname.Peony: ruleDouble, blockname.TallGrass: ruleDouble, blockname.LargeFern: ruleDouble,
	blockname.PitcherPlant: ruleDouble,
	blockname.LeafLitter:   ruleLitter, blockname.PinkPetals: ruleBed, blockname.Wildflowers: ruleBed,
	blockname.BrownMushroom: ruleMushroom, blockname.RedMushroom: ruleMushroom,
	blockname.Waterlily:         ruleLily,
	blockname.MangrovePropagule: rulePropagule,
	blockname.SeaPickle:         rulePickle,
	blockname.CactusFlower:      ruleCactusFlower,
	blockname.ShelfMushroom:     ruleShelf,
	blockname.Seagrass:          ruleSeagrass,
}

// foliageRuleOf is the rule of the named block, false for a block that is no foliage.
func foliageRuleOf(name string) (foliageRule, bool) {
	switch {
	case blockfamily.CoralFan.Has(name):
		return ruleCoralFan, true
	case blockfamily.CoralWallFan.Has(name):
		return ruleWallFan, true
	case blockfamily.Coral.Has(name):
		return ruleCoral, true
	}
	rule, ok := foliageRules[name]
	return rule, ok
}

// wallFanFace is the face a wall coral fan's coral_direction points to.
var wallFanFace = [...]cube.Face{cube.FaceWest, cube.FaceEast, cube.FaceNorth, cube.FaceSouth}

// shelfFace is the face a shelf mushroom's cardinal_direction points to.
var shelfFace = map[string]cube.Face{
	statename.ValueSouth: cube.FaceSouth, statename.ValueWest: cube.FaceWest, statename.ValueNorth: cube.FaceNorth, statename.ValueEast: cube.FaceEast,
}

// The materials foliage rules read (BDS's MaterialType).
const (
	materialIce    = 13
	materialCactus = 15
)

const (
	seagrassShort int8 = iota
	seagrassTop
	seagrassBottom
)

var seagrassTypes = map[string]int8{
	statename.ValueDefault: seagrassShort, statename.ValueDoubleTop: seagrassTop, statename.ValueDoubleBot: seagrassBottom,
}

// seagrassDelay is how many ticks after a neighbour changed seagrass that cannot stay goes.
const seagrassDelay = 2

// fallingDepth is the liquid_depth falling water starts at.
const fallingDepth = 8

// foliageKit holds the blocks foliage rules name besides the soils.
type foliageKit struct {
	nether, wither, dry, terracotta map[uint32]bool
	hardenedClay, clay, pot, leaves uint32
	water                           uint32
	// upper is each lower double plant half's upper half.
	upper map[uint32]uint32
}

func (t *Ticker) newFoliageKit() *foliageKit {
	b := t.blocks
	k := &foliageKit{nether: map[uint32]bool{}, wither: map[uint32]bool{}, dry: map[uint32]bool{}, terracotta: map[uint32]bool{}, upper: map[uint32]uint32{}}
	names := func(m map[uint32]bool, list ...string) {
		for _, n := range list {
			if id, ok := b.Block(n); ok {
				m[id] = true
			}
		}
	}
	names(k.nether, blockname.SoulSoil, blockname.WarpedNylium, blockname.CrimsonNylium)
	names(k.wither, blockname.Netherrack, blockname.SoulSand)
	names(k.dry, blockname.Sand, blockname.RedSand, blockname.SuspiciousSand)
	k.hardenedClay, _ = b.Block(blockname.HardenedClay)
	k.clay, _ = b.Block(blockname.Clay)
	k.pot, _ = b.Block(blockname.DecoratedPot)
	k.leaves, _ = b.Block(blockname.MangroveLeaves)
	k.water, _ = b.Block(blockname.Water)
	for id := range uint32(len(t.info)) { //nolint:gosec // the registry's block count fits uint32
		if name := b.Name(id); blockfamily.Terracotta.Has(name) && !blockfamily.GlazedTerracotta.Has(name) {
			k.terracotta[id] = true
		}
		rule, ok := foliageRuleOf(b.Name(id))
		if !ok {
			continue
		}
		upper := int8(0)
		if v, _ := b.States(id)[statename.UpperBlockBit].(uint8); v != 0 {
			upper = 1
		}
		if rule == ruleSeagrass {
			v, _ := b.States(id)[statename.SeaGrassType].(string)
			upper = seagrassTypes[v]
		}
		if rule == rulePropagule {
			upper = t.newPropagule(id)
		}
		t.info[id].kind, t.info[id].crop, t.info[id].facing = kindFoliage, uint8(rule), upper
		if rule == ruleDouble && upper == 0 {
			states := maps.Clone(b.States(id))
			states[statename.UpperBlockBit] = uint8(1)
			if up, ok := b.StateID(b.Name(id), states); ok {
				k.upper[id] = up
			}
		}
	}
	return k
}

// foliageSurvives is a foliage block's canSurvive at pos; below is the block under it.
func (t *Ticker) foliageSurvives(r *world.Region, pos cube.Pos, block, below uint32, s stateInfo) bool {
	k, soils := t.foliageKit, t.grassKit.soils
	switch foliageRule(s.crop) {
	case ruleNetherFlower:
		return k.nether[below] || soils[below]
	case ruleWitherRose:
		return soils[below] || k.wither[below]
	case ruleDeadBush:
		// The dirt blocks but farmland, as sugar cane.
		return soils[below] && t.state(below).kind != kindFarmland || t.hasTag(below, tagSand) || below == k.hardenedClay || k.terracotta[below]
	case ruleDryGrass:
		return k.dry[below] || below == k.hardenedClay || k.terracotta[below] || soils[below]
	case ruleAzalea:
		return below == k.clay || soils[below]
	case ruleDouble:
		name := t.blocks.Name(block)
		if s.facing == 1 {
			if t.blocks.Name(below) != name {
				return false
			}
			soil, ok := r.Block(pos.Add(cube.Pos{0, -2, 0}), 0)
			return !ok || soils[soil]
		}
		above, ok := r.Block(pos.Side(cube.FaceUp), 0)
		return (!ok || t.blocks.Name(above) == name) && soils[below]
	case ruleBed:
		if liq, ok := r.Block(pos, 1); ok {
			if m := t.blocks.Properties(liq).Material; m == registry.MaterialWater || m == registry.MaterialLava {
				return false
			}
		}
		return t.hasTag(below, tagDirt)
	case ruleMushroom, ruleLitter:
		return !t.liquidAt(r, pos) && t.topHolds(below)
	case ruleLily:
		return t.waterSourceAt(r, pos.Side(cube.FaceDown)) || t.blocks.Properties(below).Material == materialIce
	case ruleSpawn:
		return t.waterSourceAt(r, pos.Side(cube.FaceDown))
	case rulePropagule:
		if s.facing == propaguleHanging {
			above, ok := r.Block(pos.Side(cube.FaceUp), 0)
			return !ok || t.blocks.Name(above) == t.blocks.Name(k.leaves)
		}
		return soils[below] || below == k.clay
	case rulePickle:
		return below == k.pot || t.topHolds(below)
	case ruleCoral:
		return t.state(below).kind != kindFarmland && t.topHolds(below)
	case ruleCoralFan:
		return t.topHolds(below)
	case ruleWallFan:
		d, _ := t.blocks.States(block)[statename.CoralDirection].(int32)
		if d < 0 || int(d) >= len(wallFanFace) {
			return true
		}
		return t.heldFrom(r, pos, wallFanFace[d])
	case ruleShelf:
		d, _ := t.blocks.States(block)[statename.CardinalDirection].(string)
		f, ok := shelfFace[d]
		return !ok || t.heldFrom(r, pos, f)
	case ruleSeagrass:
		return t.seagrassSurvives(r, pos, below, s)
	case ruleCactusFlower:
		return soils[below] || t.blocks.Properties(below).Material == materialCactus || t.topHolds(below)
	}
	return soils[below]
}

// seagrassSurvives is seagrass's canSurvive at pos; below is the block under it.
func (t *Ticker) seagrassSurvives(r *world.Region, pos cube.Pos, below uint32, s stateInfo) bool {
	// Before seagrass is placed the water is the block itself; after, it is in the second layer.
	w, ok := r.Block(pos, 1)
	if ok && w == t.blocks.Air() {
		w, ok = r.Block(pos, 0)
	}
	if !ok || t.blocks.Properties(w).Material != materialWater {
		return false
	}
	switch s.facing {
	case seagrassTop:
		return t.isSeagrass(below, seagrassBottom)
	case seagrassBottom:
		above, ok := r.Block(pos.Side(cube.FaceUp), 0)
		return (!ok || t.isSeagrass(above, seagrassTop)) && t.topHolds(below)
	}
	if d, _ := t.blocks.States(w)[statename.LiquidDepth].(int32); d > 0 && d < fallingDepth {
		return false
	}
	return !t.seabedKit.fences[below] && below != t.bambooKit.magma && below != t.bambooKit.soul && t.topHolds(below)
}

// isSeagrass reports whether block is seagrass of type half.
func (t *Ticker) isSeagrass(block uint32, half int8) bool {
	s := t.state(block)
	return s.kind == kindFoliage && foliageRule(s.crop) == ruleSeagrass && s.facing == half
}

// foliageDelay is how long after a neighbour changed a plant that cannot stay goes.
func foliageDelay(s stateInfo) int32 {
	if s.kind == kindFoliage {
		switch foliageRule(s.crop) {
		case ruleSeagrass:
			return seagrassDelay
		case ruleCoral:
			return coralPlantDelay
		}
	}
	return surviveDelay
}

// IsDoublePlant reports whether block is a half of a flower, grass or fern two blocks high. Safe
// from any goroutine.
func (t *Ticker) IsDoublePlant(block uint32) bool {
	s := t.state(block)
	return s.kind == kindFoliage && foliageRule(s.crop) == ruleDouble
}

// SetHalf sets a half of a double plant without its other half, which a lower one set the usual way
// brings along. Runs: owner of the chunk.
func (t *Ticker) SetHalf(r *world.Region, pos cube.Pos, half uint32) { t.quietSet(r, pos, half) }

// KeepsWater reports whether block is a live plant of the water: kelp, seagrass, a sea pickle or a
// coral fan that is not dead. Set by a command, it brings its own water source, and set without a
// hold it breaks by itself, leaving that water. Measured on BDS. Safe from any goroutine.
func (t *Ticker) KeepsWater(block uint32) bool {
	s := t.state(block)
	switch {
	case s.kind == kindKelp:
		return true
	case s.kind != kindFoliage:
		return false
	}
	switch foliageRule(s.crop) {
	case ruleSeagrass:
		return true
	case rulePickle:
		return t.pickleKit.of[block][1] == 0
	case ruleCoralFan, ruleWallFan:
		return t.seabedKit.live[block]
	}
	return false
}

// waterPlantPlaced has a plant of the water that was just set look for its hold, one tick later
// (seagrass two), when what holds it may have been set as well.
func (t *Ticker) waterPlantPlaced(r *world.Region, pos cube.Pos) {
	now, ok := r.Block(pos, 0)
	if !ok || !t.KeepsWater(now) {
		return
	}
	s := t.state(now)
	if s.kind == kindKelp && !t.kelpSurvives(r, pos) || s.kind == kindFoliage && !t.plantSurvives(r, pos, s) {
		r.ScheduleTick(pos, now, foliageDelay(s), 0)
	}
}

// liquidAt reports whether water or lava is in the block at pos.
func (t *Ticker) liquidAt(r *world.Region, pos cube.Pos) bool {
	for layer := range uint8(2) {
		if b, ok := r.Block(pos, layer); ok {
			if m := t.blocks.Properties(b).Material; m == registry.MaterialWater || m == registry.MaterialLava {
				return true
			}
		}
	}
	return false
}

// waterSourceAt reports whether a water source is in the block at pos, in either layer.
func (t *Ticker) waterSourceAt(r *world.Region, pos cube.Pos) bool {
	for layer := range uint8(2) {
		if b, ok := r.Block(pos, layer); ok && t.blocks.Name(b) == t.blocks.Name(t.foliageKit.water) {
			if d, _ := t.blocks.States(b)[statename.LiquidDepth].(int32); d == 0 {
				return true
			}
		}
	}
	return false
}

// heldFrom reports whether the block behind pos, opposite to f, holds things on its face f.
func (t *Ticker) heldFrom(r *world.Region, pos cube.Pos, f cube.Face) bool {
	behind, ok := r.Block(pos.Side(f.Opposite()), 0)
	if !ok {
		return true
	}
	h := t.support.Load()
	return h != nil && (*h)(behind, f)
}

// topHolds reports whether block's top face holds what stands on it (SetSupport's answer).
func (t *Ticker) topHolds(block uint32) bool {
	f := t.support.Load()
	return f != nil && (*f)(block, cube.FaceUp)
}

// SupportFunc reports whether a block's face holds what is attached to it.
type SupportFunc func(block uint32, face cube.Face) bool

// SetSupport sets what says a block's face holds things (the attach table), which mushrooms,
// sea pickles and cactus flowers stand on. Without it they stand on nothing but their lists.
// Runs: any goroutine.
func (t *Ticker) SetSupport(f SupportFunc) {
	if f == nil {
		t.support.Store(nil)
		return
	}
	t.support.Store(&f)
}

// hasTag reports whether block carries tag.
func (t *Ticker) hasTag(block uint32, tag string) bool {
	for _, g := range t.blocks.Tags(block) {
		if g == tag {
			return true
		}
	}
	return false
}

// doublePlantMayPlace is BDS's mayPlace for a double plant's lower half: no water
// or lava where it goes, room for the upper half in the dimension, soil under it, and air or
// water above.
func (t *Ticker) doublePlantMayPlace(r *world.Region, pos cube.Pos) bool {
	for layer := range uint8(2) {
		if b, ok := r.Block(pos, layer); ok {
			if m := t.blocks.Properties(b).Material; m == registry.MaterialWater || m == registry.MaterialLava {
				return false
			}
		}
	}
	if pos[1]+1 > r.Dimension().Range()[1] {
		return false
	}
	below, ok := r.Block(pos.Side(cube.FaceDown), 0)
	if !ok || !t.grassKit.soils[below] {
		return false
	}
	above, ok := r.Block(pos.Side(cube.FaceUp), 0)
	return ok && (above == t.blocks.Air() || t.blocks.Properties(above).Material == registry.MaterialWater)
}

// doublePlantPlaced is a double plant's onPlace: a lower half puts its upper half
// above it.
func (t *Ticker) doublePlantPlaced(r *world.Region, pos cube.Pos, block uint32) {
	if up, ok := t.foliageKit.upper[block]; ok {
		t.set(r, pos.Side(cube.FaceUp), up)
	}
}

// DoublePlantUpper reports whether block is the upper half of a double plant (tall grass,
// large fern, sunflower, lilac, rose bush, peony, pitcher plant).
func (t *Ticker) DoublePlantUpper(block uint32) bool {
	s := t.state(block)
	return s.kind == kindFoliage && foliageRule(s.crop) == ruleDouble && s.facing == 1
}

// Mushrooms spreading, matching BDS 1.26.70 (read in the code): in 1 of 25 random ticks, unless 5 of
// the kind (itself among them) stand within 4 blocks on x and z and 1 on y, a spore takes 5 steps of up
// to 1 block on every axis. It goes on only from a place where it could stand, and grows at the last.
const (
	mushroomOdds    = 25
	mushroomCrowd   = 5
	mushroomReach   = 4
	mushroomReachY  = 1
	mushroomWanders = 4
)

// mushroomTick is a mushroom's random tick.
func (t *Ticker) mushroomTick(r *world.Region, pos cube.Pos, block uint32) {
	rng := t.rng(r)
	if rng.IntN(mushroomOdds) != 0 {
		return
	}
	near := 0
	for dx := -mushroomReach; dx <= mushroomReach; dx++ {
		for dz := -mushroomReach; dz <= mushroomReach; dz++ {
			for dy := -mushroomReachY; dy <= mushroomReachY; dy++ {
				if b, ok := r.Block(pos.Add(cube.Pos{dx, dy, dz}), 0); ok && b == block {
					if near++; near >= mushroomCrowd {
						return
					}
				}
			}
		}
	}
	from := pos
	for range mushroomWanders {
		if at := t.sporeStep(r, from); t.mushroomFits(r, at, block) {
			from = at
		}
	}
	if at := t.sporeStep(r, from); t.mushroomFits(r, at, block) {
		t.change(r, Spread, pos, at, block)
	}
}

// sporeStep is a place at most one block from from on every axis; its own height is likeliest.
func (t *Ticker) sporeStep(r *world.Region, from cube.Pos) cube.Pos {
	rng := t.rng(r)
	dx := rng.IntN(3) - 1
	dy := rng.IntN(2) - rng.IntN(2)
	return from.Add(cube.Pos{dx, dy, rng.IntN(3) - 1})
}

// mushroomFits reports whether at is air the mushroom block can stand in.
func (t *Ticker) mushroomFits(r *world.Region, at cube.Pos, block uint32) bool {
	b, ok := r.Block(at, 0)
	below, loaded := r.Block(at.Side(cube.FaceDown), 0)
	return ok && loaded && b == t.blocks.Air() && t.foliageSurvives(r, at, block, below, t.state(block))
}
