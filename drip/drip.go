// Package drip is pointed dripstone dripping water and lava into cauldrons, as BDS 1.26.60
// does it: a stalactite's random tick finds the source above its base
// and a cauldron below its tip that takes it, shows the drip and queues a tick on the
// cauldron; the cauldron's queued tick (CauldronBlock's BlockQueuedTickEvent handler,
// its dripstone part) looks up for a tip again and fills it. The research note is
// private. The cauldron itself (levels, block entity) is the player package's, reached
// through Cauldrons.
package drip

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

const (
	nameDripstone = "minecraft:pointed_dripstone"
	nameIcicle    = "minecraft:icicle"
	nameCauldron  = "minecraft:cauldron"
	nameWater     = "minecraft:water"
	nameLava      = "minecraft:lava"

	stateHanging   = "hanging"
	stateThickness = "dripstone_thickness"
	stateAttached  = "attached_bit"
	stateDepth     = "liquid_depth"
	thicknessTip   = "tip"

	// reach is how far BDS looks: from a tip up to its base, from a tip down to a cauldron,
	// and from a cauldron up to a tip.
	reach = 10
	// waterOdds and lavaOdds are the random tick's chances a base with water or lava above it
	// drips (BDS's random float at most 0.42 or 0.07).
	waterOdds = 0.42
	lavaOdds  = 0.07
	// tickDelay is added to the drop's height for the cauldron's tick.
	tickDelay = 50
	// dripParticle is the drip LevelEvent's data: the dripstone drip particle, +1 for lava.
	dripParticle = 0x1C
)

// kind is what the dripping reads of a block state.
type kind uint8

const (
	kindOther kind = iota
	// kindHanging is a hanging pointed dripstone that is not its tip, kindTip its tip.
	kindHanging
	kindTip
	kindCauldron
	// kindWater and kindLava are sources (liquid_depth 0).
	kindWater
	kindLava
	// kindStanding is a standing pointed dripstone (a stalagmite) that is not its tip,
	// kindStandingTip its tip.
	kindStanding
	kindStandingTip
	// The same four for icicles, which share dripstone's support and falling (matches BDS)
	// but never drip.
	kindIcicleHanging
	kindIcicleTip
	kindIcicleStanding
	kindIcicleStandingTip
)

// Cauldrons is the cauldron side. Runs: owner of the region.
type Cauldrons interface {
	// DripAccepts reports whether the cauldron at pos takes a drip of lava, or of water.
	DripAccepts(r *world.Region, pos cube.Pos, lava bool) bool
	// Drip fills the cauldron at pos from a stalactite.
	Drip(r *world.Region, pos cube.Pos, lava bool)
}

// Ticker adds dripping into cauldrons, and pointed dripstone breaking and falling, to another
// BlockTicker.
type Ticker struct {
	world.BlockTicker
	air   uint32
	kinds []kind
	// attached marks icicle states with attached_bit set.
	attached []bool
	// heat is what magma melting reads of each state.
	heat      []heat
	blocks    *registry.Blocks
	cauldrons Cauldrons
	falls     Falls
}

// NewTicker returns a Ticker that hands everything else to next.
func NewTicker(blocks *registry.Blocks, cauldrons Cauldrons, falls Falls, next world.BlockTicker) *Ticker {
	t := &Ticker{BlockTicker: next, air: blocks.Air(), cauldrons: cauldrons, falls: falls,
		kinds: make([]kind, blocks.Count()), attached: make([]bool, blocks.Count()),
		heat: make([]heat, blocks.Count()), blocks: blocks}
	for id := range uint32(blocks.Count()) { //nolint:gosec // block counts fit
		t.kinds[id] = kindOf(blocks, id)
		t.heat[id] = heatOf(blocks, id)
		if t.kinds[id] >= kindIcicleHanging {
			a, _ := blocks.States(id)[stateAttached].(uint8)
			t.attached[id] = a != 0
		}
	}
	return t
}

// icicleKind maps a dripstone kind to the icicle's.
func icicleKind(k kind) kind {
	switch k {
	case kindHanging:
		return kindIcicleHanging
	case kindTip:
		return kindIcicleTip
	case kindStanding:
		return kindIcicleStanding
	}
	return kindIcicleStandingTip
}

// kindOf reads one state.
func kindOf(blocks *registry.Blocks, id uint32) kind {
	states := blocks.States(id)
	switch blocks.Name(id) {
	case nameDripstone, nameIcicle:
		var k kind
		th, _ := states[stateThickness].(string)
		hanging, _ := states[stateHanging].(uint8)
		switch {
		case hanging == 0 && th == thicknessTip:
			k = kindStandingTip
		case hanging == 0:
			k = kindStanding
		case th == thicknessTip:
			k = kindTip
		default:
			k = kindHanging
		}
		if blocks.Name(id) == nameIcicle {
			return icicleKind(k)
		}
		return k
	case nameCauldron:
		return kindCauldron
	case nameWater, nameLava:
		if depth, _ := states[stateDepth].(int32); depth != 0 {
			return kindOther
		}
		if blocks.Name(id) == nameLava {
			return kindLava
		}
		return kindWater
	}
	return kindOther
}

func (t *Ticker) kind(r *world.Region, pos cube.Pos) kind {
	b, ok := r.Block(pos, 0)
	if !ok || int(b) >= len(t.kinds) {
		return kindOther
	}
	return t.kinds[b]
}

// RandomTicks adds hanging pointed dripstone and every icicle.
func (t *Ticker) RandomTicks(block uint32, layer uint8) bool {
	if layer == 0 && int(block) < len(t.kinds) {
		if k := t.kinds[block]; k == kindHanging || k == kindTip || isIcicle(k) {
			return true
		}
	}
	return t.BlockTicker != nil && t.BlockTicker.RandomTicks(block, layer)
}

// RandomTick is BDS's pointed dripstone random tick, its cauldron part: the base of a
// stalactite with a source above it, by chance, drips toward a cauldron that takes it.
func (t *Ticker) RandomTick(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if layer == 0 && int(block) < len(t.kinds) && isIcicle(t.kinds[block]) {
		t.tickIcicle(r, pos, block)
		return
	}
	if layer != 0 || int(block) >= len(t.kinds) || (t.kinds[block] != kindHanging && t.kinds[block] != kindTip) {
		if t.BlockTicker != nil {
			t.BlockTicker.RandomTick(r, pos, block, layer)
		}
		return
	}
	lava, ok := t.fluidAbove(r, pos)
	if !ok {
		return
	}
	odds := float32(waterOdds)
	if lava {
		odds = lavaOdds
	}
	if rand.Float32() > odds { //nolint:gosec // gameplay chance, not a secret
		return
	}
	t.dripFromBase(r, pos, lava)
}

// dripFromBase matches BDS: only the base (no dripstone above it) drips; its tip, then
// the cauldron under it, then the drip particle and the cauldron's tick.
func (t *Ticker) dripFromBase(r *world.Region, base cube.Pos, lava bool) {
	if k := t.kind(r, base.Side(cube.FaceUp)); k == kindHanging || k == kindTip {
		return
	}
	tip, ok := t.tipBelow(r, base)
	if !ok {
		return
	}
	at, ok := t.cauldronBelow(r, tip, lava)
	if !ok {
		return
	}
	data := int32(dripParticle)
	if lava {
		data++
	}
	r.Broadcast(tip, &packet.LevelEvent{
		EventType: packet.LevelEventParticlesDripstoneDrip, EventData: data,
		Position: mgl32.Vec3{float32(tip[0]), float32(tip[1]), float32(tip[2])},
	}, nil)
	if b, ok := r.Block(at, 0); ok {
		r.ScheduleTick(at, b, int32(tip[1]-at[1]+tickDelay), 0) //nolint:gosec // within reach
	}
}

// tipBelow follows a stalactite down from pos to its tip, within reach (see lowestHanging).
func (t *Ticker) tipBelow(r *world.Region, pos cube.Pos) (cube.Pos, bool) {
	return t.lowestHanging(r, pos, reach)
}

// fluidAbove matches BDS: from a hanging dripstone up past the stalactite to the block
// it hangs from (within reach), then the source on top of that block, lava or water.
func (t *Ticker) fluidAbove(r *world.Region, pos cube.Pos) (lava, ok bool) {
	for range reach {
		pos = pos.Side(cube.FaceUp)
		if k := t.kind(r, pos); k == kindHanging || k == kindTip {
			continue
		}
		switch t.kind(r, pos.Side(cube.FaceUp)) {
		case kindWater:
			return false, true
		case kindLava:
			return true, true
		}
		return false, false
	}
	return false, false
}

// cauldronBelow matches BDS: the first block under the tip that is a cauldron taking
// the fluid, through air only, within reach.
func (t *Ticker) cauldronBelow(r *world.Region, tip cube.Pos, lava bool) (cube.Pos, bool) {
	rg := r.Dimension().Range()
	pos := tip
	for range reach {
		pos = pos.Side(cube.FaceDown)
		if pos[1] < rg[0] {
			return pos, false
		}
		if t.kind(r, pos) == kindCauldron && t.cauldrons.DripAccepts(r, pos, lava) {
			return pos, true
		}
		if b, ok := r.Block(pos, 0); !ok || b != t.air {
			return pos, false
		}
	}
	return pos, false
}

// QueuedTick is the cauldron's queued tick, its dripstone part: a tip within reach above,
// through air, with a source above its base, fills the cauldron if it takes the fluid. A
// pointed dripstone's own tick is in fall.go.
func (t *Ticker) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
	if int(block) < len(t.heat) && t.heat[block] == heatMagma {
		t.tickMagma(r, pos, block)
		return
	}
	if int(block) < len(t.kinds) && isSpeleothem(t.kinds[block]) {
		t.tickDripstone(r, pos, block)
		return
	}
	if int(block) >= len(t.kinds) || t.kinds[block] != kindCauldron {
		if t.BlockTicker != nil {
			t.BlockTicker.QueuedTick(r, pos, block)
		}
		return
	}
	tip, ok := t.tipAbove(r, pos)
	if !ok {
		return
	}
	lava, ok := t.fluidAbove(r, tip)
	if !ok || !t.cauldrons.DripAccepts(r, pos, lava) {
		return
	}
	t.cauldrons.Drip(r, pos, lava)
}

// tipAbove looks up from a cauldron through air for a stalactite's tip, within reach.
func (t *Ticker) tipAbove(r *world.Region, pos cube.Pos) (cube.Pos, bool) {
	rg := r.Dimension().Range()
	for range reach {
		pos = pos.Side(cube.FaceUp)
		if pos[1] > rg[1] {
			return pos, false
		}
		if k := t.kind(r, pos); k == kindHanging || k == kindTip {
			return pos, true
		}
		if b, ok := r.Block(pos, 0); !ok || b != t.air {
			return pos, false
		}
	}
	return pos, false
}
