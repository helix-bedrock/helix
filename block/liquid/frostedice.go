package liquid

import (
	"math/rand/v2"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Frosted ice's ticking, matching BDS: ice put down asks for a tick 20 to
// 39 ticks on, on the random ticking queue, whose clock goes with the random tick speed (at
// speed 0 no ice cracks, at 20 it takes a tick or two), and each tick may crack it one stage, then asks for the next while the ice is
// still there. A crack at the last stage melts the ice into water. Frost Walker boots make the
// ice (the player package); the cracking is the player package's too, reached through Ice.

// FrostedIce is the frosted ice block.
const FrostedIce = blockname.FrostedIce

const (
	// A tick waits minDelay ticks and up to extraDelay-1 more.
	minDelay   = 20
	extraDelay = 20
	// meltLight is the brightness the ice must pass, less its age and the light it dampens
	// itself, to crack: that of a light of 12 beside it.
	meltLight = 11
	// crowded is how many frosted ice neighbours keep the ice from cracking, two times in
	// three.
	crowded = 2
	// crowdedChance is the one-in chance the neighbours are not counted.
	crowdedChance = 3
)

// sides are the six blocks around the ice whose frosted ice is counted.
var sides = [...]cube.Face{cube.FaceUp, cube.FaceDown, cube.FaceNorth, cube.FaceSouth, cube.FaceWest, cube.FaceEast}

// Ice is the engine side of the ice's tick. Runs: owner of the region.
type Ice interface {
	// CrackFrostedIce moves the frosted ice at pos one stage on, melting it into water at
	// the last stage and cracking the frosted ice around it once.
	CrackFrostedIce(r *world.Region, pos cube.Pos, block uint32)
	// SkyDarken is how much the time of day and the weather take off sky light in r.
	SkyDarken(r *world.Region) int32
}

// FrostedIceTicker adds frosted ice to another BlockTicker.
type FrostedIceTicker struct {
	world.BlockTicker
	blocks *registry.Blocks
	ice    Ice
	// frosted marks the frosted ice states; melt is the brightness each one must pass to
	// crack.
	frosted []bool
	melt    []int32
}

// NewFrostedIceTicker returns a FrostedIceTicker that hands everything else to next.
func NewFrostedIceTicker(blocks *registry.Blocks, ice Ice, next world.BlockTicker) *FrostedIceTicker {
	n := blocks.Count()
	t := &FrostedIceTicker{BlockTicker: next, blocks: blocks, ice: ice, frosted: make([]bool, n), melt: make([]int32, n)}
	for id := range uint32(n) { //nolint:gosec // block counts fit
		if blocks.Name(id) == FrostedIce {
			t.frosted[id] = true
			age, _ := blocks.States(id)[statename.Age].(int32)
			t.melt[id] = meltLight - age - int32(blocks.FilteringBlock(id))
		}
	}
	return t
}

// IsFrosted reports whether block is frosted ice, any stage.
func (t *FrostedIceTicker) IsFrosted(block uint32) bool {
	return int(block) < len(t.frosted) && t.frosted[block]
}

// schedule asks for the ice's next tick, with the default state as BDS queues it.
func (t *FrostedIceTicker) schedule(r *world.Region, pos cube.Pos, block uint32) {
	r.ScheduleRandomTick(pos, t.blocks.Default(block), minDelay+rand.Int32N(extraDelay), 0) //nolint:gosec // game randomness
}

// Placed asks for the first tick of ice put down.
func (t *FrostedIceTicker) Placed(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if layer == 0 && t.IsFrosted(block) {
		t.schedule(r, pos, block)
	}
	if t.BlockTicker != nil {
		t.BlockTicker.Placed(r, pos, block, layer)
	}
}

// QueuedTick cracks the ice when its surroundings melt it, then asks for the next tick of
// ice still there.
func (t *FrostedIceTicker) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
	if !t.IsFrosted(block) {
		if t.BlockTicker != nil {
			t.BlockTicker.QueuedTick(r, pos, block)
		}
		return
	}
	now, ok := r.Block(pos, 0)
	if !ok || !t.IsFrosted(now) {
		return
	}
	if t.melts(r, pos, now) && t.ice != nil {
		t.ice.CrackFrostedIce(r, pos, now)
	}
	if now, ok = r.Block(pos, 0); ok && t.IsFrosted(now) {
		t.schedule(r, pos, now)
	}
}

// melts reports whether the ice at pos cracks this tick, matching BDS: two times in three
// it needs at most one frosted ice block among its six neighbours, and the brightness at
// the ice must pass the state's limit.
func (t *FrostedIceTicker) melts(r *world.Region, pos cube.Pos, block uint32) bool {
	if rand.IntN(crowdedChance) != 0 { //nolint:gosec // game randomness
		n := 0
		for _, f := range sides {
			if b, ok := r.Block(pos.Side(f), 0); ok && t.IsFrosted(b) {
				n++
			}
		}
		if n >= crowded {
			return false
		}
	}
	var darken int32
	if t.ice != nil {
		darken = t.ice.SkyDarken(r)
	}
	return int32(r.Brightness(pos, uint8(min(max(darken, 0), world.MaxLight)))) > t.melt[block] //nolint:gosec // 0 to 15
}

// Next is the ticker this one hands every call it does not take to.
func (t *FrostedIceTicker) Next() world.BlockTicker { return t.BlockTicker }

// PassesNeighbour reports true: this ticker has no NeighbourChanged of its own.
func (*FrostedIceTicker) PassesNeighbour(uint32, uint8) bool { return true }

// PassesPlaced reports whether block on layer is not frosted ice, so Placed only hands it on.
func (t *FrostedIceTicker) PassesPlaced(block uint32, layer uint8) bool {
	return layer != 0 || !t.IsFrosted(block)
}

// PassesQueued implements world.ChainLink: only frosted ice ticks.
func (t *FrostedIceTicker) PassesQueued(block uint32) bool { return !t.IsFrosted(block) }
