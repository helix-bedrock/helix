// Package fall is gravity for blocks, as BDS 1.26.60 does it: sand, gravel, concrete
// powder, anvils, the dragon egg and snow layers turn into a falling block when what is
// under them lets them fall, and the falling block settles where it lands.
//
// This package decides when a block falls and how it settles; the falling block itself is
// an entity, made by the StartFunc the Ticker is given (the engine's player package).
//
// Read from BDS 1.26.60: the falling block's placing, neighbour change, tick, free-to-fall
// test, starting to fall, waking the blocks around and landing; the snow layer's tick,
// neighbour change, free-to-fall test, support check, starting to fall, stopping and
// landing.
//
// API: advanced (block behaviour follows Minecraft versions).
package fall

import (
	"strings"

	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/drip"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Kind is how a block state falls.
type Kind uint8

// The kinds of falling.
const (
	// None does not fall.
	None Kind = iota
	// Block is BDS's FallingBlock: it falls when what is below it is free to fall into,
	// lowest block of a column first.
	Block
	// Snow is BDS's TopSnowBlock: it only looks again when the block right under it
	// changes, falls through leaves too, and lands by adding its layers to snow below.
	Snow
	// Scaffold is BDS's ScaffoldingBlock: it falls or breaks once nothing holds it up
	// (scaffolding.go).
	Scaffold
)

// BDS's tick delays: onPlace and a neighbour other than the one below wait 2 ticks, the
// block below changing 1.
const (
	delayPlaced = 2
	delayBelow  = 1
	delayAround = 2
	// delayStuck is the wait after something stuck in a falling block looks at it.
	delayStuck = 2
)

// Materials the rules read, beside the ones package registry names.
const (
	materialAir           = 0
	materialLeaves        = 7
	materialPlant         = 8
	materialIce           = 13
	materialBarrier       = 19
	materialStructureVoid = 22
)

// Blocks the rules name.
const (
	// snowLayers is how many snow layers fill a block.
	snowLayers = attach.SnowFull + 1
)

// fallingNames are the blocks BDS registers as FallingBlock subclasses that fall the plain
// way (the 1.26.60 block registration): sand and red sand (SandBlock), gravel,
// the dragon egg, the anvils and every concrete powder (whose hardening in water is its
// own), and suspicious sand and gravel, which break where they land (the engine's player
// package) and whose brushing decays on their block entity. Scaffolding, pointed dripstone
// and icicles are FallingBlocks too, but with their own tick: they are not here.
var fallingNames = map[string]bool{
	blockname.Sand: true, blockname.RedSand: true, blockname.Gravel: true,
	blockname.DragonEgg: true, blockname.Anvil: true, blockname.ChippedAnvil: true,
	blockname.DamagedAnvil: true, blockname.DeprecatedAnvil: true,
	blockname.SuspiciousSand: true, blockname.SuspiciousGravel: true,
}

// isCoral reports whether name is a coral a falling block falls into (BDS's five block
// lists): the plants, fans and wall fans, live and dead.
func isCoral(name string) bool {
	return blockfamily.Coral.Has(name) || blockfamily.CoralFan.Has(name) || blockfamily.CoralWallFan.Has(name)
}

// stateInfo is what the rules read of a block state, kept per state so the checks that run
// on every neighbour change do not look up names.
type stateInfo struct {
	kind Kind
	// falls is set for every FallingBlock, also those that fall by another package's tick
	// (pointed dripstone and icicles), whose kind is None.
	falls bool
	// free is FallingBlock's isFreeToFall for this block below it.
	free bool
	// leaves is set for leaves material, which snow also falls through.
	leaves bool
	// replaceable is BDS's canBeBuiltOver: a landing block takes its place.
	replaceable bool
	// snowHeight is a snow layer's height + 1, 0 for any other block.
	snowHeight int8
	covered    bool
	// snowlogs is a block that snow covers by moving it to the second layer.
	snowlogs bool
	// noSnow is ice and barrier material, which never hold snow.
	noSnow   bool
	material uint8
	// stability, checked and bottom are a scaffolding state's stability, stability_check
	// and bottom.
	stability int8
	checked   bool
	bottom    bool
	// hardened is the concrete a concrete powder becomes in water, 0 for any other block.
	hardened uint32
}

// SupportFunc reports whether block holds something on face, as BDS's
// canProvideSupport (attach.Table.Supports).
type SupportFunc func(block uint32, face cube.Face) bool

// Table holds the falling rules. It does not change after New, so any region may read it.
type Table struct {
	_ struct{} `image:"-"` // the same for good: never part of a world's image (debug/playback)

	blocks  *registry.Blocks
	air     uint32
	info    []stateInfo
	support SupportFunc
	// snowSupport tells which blocks hold a snow layer on top; support when unset.
	snowSupport SupportFunc
	// snow is the snow layer by height, and covered the same with covered_bit set.
	snow, covered [snowLayers]uint32
	// scaffold is the scaffolding state by stability, stability_check and bottom.
	scaffold [scaffoldLoose + 1][2][2]uint32
}

// New reads the rules for every block state. support tells which blocks hold scaffolding,
// and a snow layer until SetSnowSupport.
func New(blocks *registry.Blocks, support SupportFunc) (*Table, error) {
	bp, err := data.BreakPlaceData()
	if err != nil {
		return nil, err
	}
	replaceable := map[string]bool{}
	for _, n := range bp.Replaceable {
		replaceable[n] = true
	}
	free := map[string]bool{blockname.Fire: true, blockname.SoulFire: true, blockname.SnowLayer: true}
	t := &Table{blocks: blocks, air: blocks.Air(), info: make([]stateInfo, blocks.Count()), support: support}
	for id := range t.info {
		b := uint32(id) //nolint:gosec // state counts fit uint32
		name, props := blocks.Name(b), blocks.Properties(b)
		m := props.Material
		in := stateInfo{
			material: m, leaves: m == materialLeaves, noSnow: m == materialIce || m == materialBarrier,
			replaceable: b == t.air || replaceable[name],
			snowlogs:    props.Precipitation == data.PrecipitationSnowlogging,
			free: free[name] || isCoral(name) || m == materialAir || m == materialPlant || m == materialStructureVoid ||
				m == registry.MaterialWater || m == registry.MaterialLava || m == registry.MaterialBubbleColumn,
		}
		switch {
		case fallingNames[name] || blockfamily.ConcretePowder.Has(name):
			in.kind = Block
			in.hardened = hardenedState(blocks, name)
		case name == blockname.SnowLayer:
			in.kind = Snow
			states := blocks.States(b)
			h, _ := states[statename.Height].(int32)
			c, _ := states[statename.CoveredBit].(uint8)
			in.snowHeight, in.covered = int8(min(max(h, 0), attach.SnowFull))+1, c != 0 //nolint:gosec // clamped
		case name == blockname.Scaffolding:
			in.kind = Scaffold
			in.stability, in.checked, in.bottom = scaffoldStates(blocks.States(b))
		}
		in.falls = in.kind != None || drip.Is(name)
		t.info[id] = in
	}
	t.findScaffolds()
	for h := range snowLayers {
		for c := range uint8(2) {
			id, ok := blocks.StateID(blockname.SnowLayer, map[string]any{statename.Height: int32(h), statename.CoveredBit: c}) //nolint:gosec // h is at most 7
			if !ok {
				continue
			}
			if c == 0 {
				t.snow[h] = id
			} else {
				t.covered[h] = id
			}
		}
	}
	return t, nil
}

func (t *Table) state(b uint32) *stateInfo {
	if int(b) < len(t.info) {
		return &t.info[b]
	}
	return &stateInfo{}
}

// Kind returns how block falls.
func (t *Table) Kind(block uint32) Kind { return t.state(block).kind }

// Layers returns a snow layer's number of layers (1 to 8), 0 for any other block.
func (t *Table) Layers(block uint32) int { return int(t.state(block).snowHeight) }

// FreeBelow reports whether a block of kind k at pos can fall: BDS's isFreeToFall, which
// looks at the block under it. Air, fire, liquids, plants, snow layers, corals and
// structure voids let a block fall into them; snow falls through leaves as well.
func (t *Table) FreeBelow(r *world.Region, pos cube.Pos, k Kind) bool {
	below, ok := r.Block(pos.Side(cube.FaceDown), 0)
	if !ok {
		return false
	}
	s := t.state(below)
	return s.free || (k == Snow && s.leaves)
}

// Stuck is what the falling block at pos does each tick something is stuck in it (an arrow, a
// trident or a fishing hook): with nothing under it, it looks in 2 ticks whether it falls.
// Measured on BDS 1.26.70: this wakes a block left hanging in the air, which no other hit
// does. Any other block does nothing. Runs: owner of the region.
func (t *Table) Stuck(r *world.Region, pos cube.Pos) {
	b, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	if s := t.state(b); s.falls && t.FreeBelow(r, pos, s.kind) {
		r.ScheduleTick(pos, b, delayStuck, 0)
	}
}

// SnowSurvives is TopSnowBlock's support check: the block at pos must be air,
// snow or a plant snow covers, and the one below a full snow layer, leaves, or a block
// that holds things on top that is not ice or a barrier.
func (t *Table) SnowSurvives(r *world.Region, pos cube.Pos) bool {
	at, ok := r.Block(pos, 0)
	if !ok {
		return false
	}
	if a := t.state(at); at != t.air && a.kind != Snow && !a.snowlogs {
		return false
	}
	below, ok := r.Block(pos.Side(cube.FaceDown), 0)
	if !ok {
		return false
	}
	s := t.state(below)
	switch {
	case s.snowHeight == snowLayers, s.leaves:
		return true
	case s.noSnow:
		return false
	}
	if t.snowSupport != nil {
		return t.snowSupport(below, cube.FaceUp)
	}
	return t.support != nil && t.support(below, cube.FaceUp)
}

// SetSnowSupport sets which blocks hold a snow layer on top: BDS asks a full hold (centre and
// edge), which the top of a fence or wall does not give. Call it before the table is used.
func (t *Table) SetSnowSupport(f SupportFunc) { t.snowSupport = f }

// StopsFalling reports whether a falling block of block at pos lands this tick, given
// whether it stands on something: BDS's shouldStopFalling. On ground it stops unless a
// moving block (a piston pushing) is in its box stretched a block down and up; a falling
// snow layer also stops over water.
func (t *Table) StopsFalling(r *world.Region, pos cube.Pos, block uint32, onGround bool) bool {
	if t.state(block).kind == Snow {
		if below, ok := r.Block(pos.Side(cube.FaceDown), 0); ok && t.state(below).material == registry.MaterialWater {
			return true
		}
	}
	if !onGround {
		return false
	}
	for y := pos[1] - 1; y <= pos[1]+1; y++ {
		b, ok := r.Block(cube.Pos{pos[0], y, pos[2]}, 0)
		if ok && t.blocks.Name(b) == blockname.MovingBlock {
			return false
		}
	}
	return true
}

// Land settles a falling block at pos, as BDS's tryToPlace, and reports whether it did;
// if not, the falling block breaks into its item. A plain falling block needs a block it
// replaces there. A snow layer needs the snow support and adds its layers to snow already
// there, up to a full block; layers left over go on top if snow can lie there.
func (t *Table) Land(r *world.Region, pos cube.Pos, block uint32) bool {
	s := t.state(block)
	if s.kind == Snow {
		return t.landSnow(r, pos, int(s.snowHeight))
	}
	at, ok := r.Block(pos, 0)
	if !ok || !t.state(at).replaceable {
		return false
	}
	r.SetBlock(pos, 0, block)
	r.UpdateNeighbours(pos)
	return true
}

func (t *Table) landSnow(r *world.Region, pos cube.Pos, layers int) bool {
	if layers <= 0 || !t.SnowSurvives(r, pos) {
		return false
	}
	at, _ := r.Block(pos, 0)
	h := int(t.state(at).snowHeight)
	if h == 0 {
		t.addSnow(r, pos, layers)
		return true
	}
	room := snowLayers - h
	t.addSnow(r, pos, min(room, layers))
	if left := layers - room; left >= 1 && left < snowLayers {
		up := pos.Side(cube.FaceUp)
		if t.SnowSurvives(r, up) {
			t.addSnow(r, up, left)
		}
	}
	return true
}

// addSnow is BDS's snow builder with n layers: n more on a snow layer, a new
// one on air, a covered one over a plant snow covers, which moves to the second layer.
func (t *Table) addSnow(r *world.Region, pos cube.Pos, n int) {
	b, ok := r.Block(pos, 0)
	if !ok || n <= 0 {
		return
	}
	s := t.state(b)
	next := t.snow[min(n, snowLayers)-1]
	switch {
	case s.snowHeight > 0:
		h := min(int(s.snowHeight)+n, snowLayers) - 1
		next = t.snow[h]
		if s.covered {
			next = t.covered[h]
		}
	case b != t.air && s.snowlogs:
		next = t.covered[min(n, snowLayers)-1]
		r.SetBlock(pos, 1, b)
	}
	r.SetBlock(pos, 0, next)
	r.UpdateNeighbours(pos)
}

// Lift empties pos of a block that starts to fall, as startFalling's setBlock to air. The
// world moves a second layer down when layer 0 turns to air, so a covered snow layer
// leaves the plant it covered.
func (t *Table) Lift(r *world.Region, pos cube.Pos) {
	r.SetBlock(pos, 0, t.air)
	r.UpdateNeighbours(pos)
}

// concrete is the family of the blocks that concrete powder hardens into, colour for colour.
const concrete blockfamily.Family = "_concrete"

// hardenedState returns the concrete of the colour of the concrete powder name, 0 if name is no
// concrete powder.
func hardenedState(blocks *registry.Blocks, name string) uint32 {
	colour, ok := strings.CutSuffix(name, string(blockfamily.ConcretePowder))
	if !ok {
		return 0
	}
	b, _ := blocks.Block(colour + string(concrete))
	return b
}

// hardens reports whether block is a concrete powder that hardens at pos: water over it or on one of
// its four sides, as BDS. Water under it does not count, nor does the water inside another block.
func (t *Table) hardens(r *world.Region, pos cube.Pos, block uint32) bool {
	if t.state(block).hardened == 0 {
		return false
	}
	for _, f := range [...]cube.Face{cube.FaceUp, cube.FaceNorth, cube.FaceSouth, cube.FaceWest, cube.FaceEast} {
		if t.isWater(r, pos.Side(f)) {
			return true
		}
	}
	return false
}

// harden turns the concrete powder block at pos into concrete if water touches it, and reports
// whether it did. Runs: owner of the region.
func (t *Table) harden(r *world.Region, pos cube.Pos, block uint32) bool {
	if !t.hardens(r, pos, block) {
		return false
	}
	r.SetBlock(pos, 0, t.state(block).hardened)
	r.UpdateNeighbours(pos)
	return true
}

// HardensFalling turns a falling concrete powder that is in water at pos into concrete there, and
// reports whether it did: like BDS it does not sink to the ground first. Runs: owner of the region.
func (t *Table) HardensFalling(r *world.Region, pos cube.Pos, block uint32) bool {
	return t.state(block).hardened != 0 && t.isWater(r, pos) && t.harden(r, pos, block)
}

// isWater reports whether the block at pos is water itself.
func (t *Table) isWater(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && t.state(b).material == registry.MaterialWater
}
