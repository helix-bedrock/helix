// Package drip is pointed dripstone growing (icicle.go) and dripping water and lava into cauldrons, as BDS 1.26.60
// does it: a stalactite's random tick finds the source above its base
// and a cauldron below its tip that takes it, shows the drip and queues a tick on the
// cauldron; the cauldron's queued tick (CauldronBlock's BlockQueuedTickEvent handler,
// its dripstone part) looks up for a tip again and fills it. The research note is
// private. The cauldron itself (levels, block entity) is the player package's, reached
// through Cauldrons.
//
// API: advanced (block behaviour follows Minecraft versions).
package drip

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

const (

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

// Kind is what the dripping reads of a block state.
type Kind uint8

const (
	// KindOther is any block without a part in dripping.
	KindOther Kind = iota
	// KindHanging is a hanging pointed dripstone that is not its tip.
	KindHanging
	// KindTip is the tip of a hanging pointed dripstone.
	KindTip
	// KindCauldron is a cauldron, which a drip fills.
	KindCauldron
	// KindWater is a water source (liquid_depth 0).
	KindWater
	// KindLava is a lava source (liquid_depth 0).
	KindLava
	// KindStanding is a standing pointed dripstone (a stalagmite) that is not its tip.
	KindStanding
	// KindStandingTip is the tip of a standing pointed dripstone.
	KindStandingTip
	// KindIcicleHanging is a hanging icicle that is not its tip. Icicles share dripstone's
	// support and falling (matches BDS) but never drip.
	KindIcicleHanging
	// KindIcicleTip is the tip of a hanging icicle.
	KindIcicleTip
	// KindIcicleStanding is a standing icicle that is not its tip.
	KindIcicleStanding
	// KindIcicleStandingTip is the tip of a standing icicle.
	KindIcicleStandingTip
	// KindSulfurHanging is a hanging sulfur spike that is not its tip. Sulfur spikes too share
	// dripstone's support and falling and never drip.
	KindSulfurHanging
	// KindSulfurTip is the tip of a hanging sulfur spike.
	KindSulfurTip
	// KindSulfurStanding is a standing sulfur spike that is not its tip.
	KindSulfurStanding
	// KindSulfurStandingTip is the tip of a standing sulfur spike.
	KindSulfurStandingTip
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
	kinds []Kind `image:"-"`
	// attached marks icicle states with attached_bit set.
	attached []bool
	// heat is what magma melting reads of each state.
	heat      []heat `image:"-"`
	blocks    *registry.Blocks
	cauldrons Cauldrons
	falls     Falls
}

// NewTicker returns a Ticker that hands everything else to next.
func NewTicker(blocks *registry.Blocks, cauldrons Cauldrons, falls Falls, next world.BlockTicker) *Ticker {
	t := &Ticker{BlockTicker: next, air: blocks.Air(), cauldrons: cauldrons, falls: falls,
		kinds: make([]Kind, blocks.Count()), attached: make([]bool, blocks.Count()),
		heat: make([]heat, blocks.Count()), blocks: blocks}
	for id := range uint32(blocks.Count()) { //nolint:gosec // block counts fit
		t.kinds[id] = kindOf(blocks, id)
		t.heat[id] = heatOf(blocks, id)
		if IsIcicle(t.kinds[id]) {
			a, _ := blocks.States(id)[statename.AttachedBit].(uint8)
			t.attached[id] = a != 0
		}
	}
	return t
}

// pieceKinds are the kinds of a dripstone-like block that is not pointed dripstone, by the kind
// a pointed dripstone in the same states has.
var pieceKinds = map[string]map[Kind]Kind{
	blockname.Icicle: {
		KindHanging: KindIcicleHanging, KindTip: KindIcicleTip,
		KindStanding: KindIcicleStanding, KindStandingTip: KindIcicleStandingTip,
	},
	blockname.SulfurSpike: {
		KindHanging: KindSulfurHanging, KindTip: KindSulfurTip,
		KindStanding: KindSulfurStanding, KindStandingTip: KindSulfurStandingTip,
	},
}

// Is reports whether the block called name is of this package's family: pointed dripstone, an
// icicle or a sulfur spike, which grow, hang and fall alike.
func Is(name string) bool { return name == blockname.PointedDripstone || pieceKinds[name] != nil }

// kindOf reads one state.
func kindOf(blocks *registry.Blocks, id uint32) Kind {
	states := blocks.States(id)
	switch name := blocks.Name(id); {
	case Is(name):
		var k Kind
		th, _ := states[statename.DripstoneThickness].(string)
		hanging, _ := states[statename.Hanging].(uint8)
		switch {
		case hanging == 0 && th == statename.ValueTip:
			k = KindStandingTip
		case hanging == 0:
			k = KindStanding
		case th == statename.ValueTip:
			k = KindTip
		default:
			k = KindHanging
		}
		if as := pieceKinds[name]; as != nil {
			return as[k]
		}
		return k
	case name == blockname.Cauldron:
		return KindCauldron
	case name == blockname.Water || name == blockname.Lava:
		if depth, _ := states[statename.LiquidDepth].(int32); depth != 0 {
			return KindOther
		}
		if name == blockname.Lava {
			return KindLava
		}
		return KindWater
	}
	return KindOther
}

func (t *Ticker) kind(r *world.Region, pos cube.Pos) Kind {
	b, ok := r.Block(pos, 0)
	if !ok || int(b) >= len(t.kinds) {
		return KindOther
	}
	return t.kinds[b]
}

// RandomTicks adds hanging pointed dripstone, hanging sulfur spikes and every icicle.
func (t *Ticker) RandomTicks(block uint32, layer uint8) bool {
	if layer == 0 && int(block) < len(t.kinds) {
		if k := t.kinds[block]; k == KindHanging || k == KindTip || IsIcicle(k) || isSulfur(k) && isHanging(k) {
			return true
		}
	}
	return layer == 0 && t.melts(block) || t.BlockTicker != nil && t.BlockTicker.RandomTicks(block, layer)
}

// RandomTick is BDS's pointed dripstone random tick: the base of a stalactite with a source
// above it, by chance, drips toward a cauldron that takes it, then the stalactite or the
// stalagmite below it may grow (icicle.go).
func (t *Ticker) RandomTick(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if layer == 0 && t.melts(block) {
		t.meltTick(r, pos, block)
		return
	}
	if layer == 0 && int(block) < len(t.kinds) && IsIcicle(t.kinds[block]) {
		t.tickIcicle(r, pos, block)
		return
	}
	if layer == 0 && int(block) < len(t.kinds) && isSulfur(t.kinds[block]) {
		if rand.Float32() < growOdds { //nolint:gosec // gameplay chance, not a secret
			t.Grow(r, pos, t.kinds[block])
		}
		return
	}
	if layer != 0 || int(block) >= len(t.kinds) || (t.kinds[block] != KindHanging && t.kinds[block] != KindTip) {
		if t.BlockTicker != nil {
			t.BlockTicker.RandomTick(r, pos, block, layer)
		}
		return
	}
	if lava, ok := t.fluidAbove(r, pos); ok {
		odds := float32(waterOdds)
		if lava {
			odds = lavaOdds
		}
		if rand.Float32() <= odds { //nolint:gosec // gameplay chance, not a secret
			t.dripFromBase(r, pos, lava)
		}
	}
	if t.falls == nil || rand.Float32() >= growOdds { //nolint:gosec // gameplay chance, not a secret
		return
	}
	// Half of the time it is the stalagmite below that grows.
	if rand.IntN(2) == 0 { //nolint:gosec // gameplay chance, not a secret
		t.Grow(r, pos, t.kinds[block])
	} else {
		t.GrowStalagmite(r, pos, t.kinds[block])
	}
}

// dripFromBase matches BDS: only the base (no dripstone above it) drips; its tip, then
// the cauldron under it, then the drip particle and the cauldron's tick.
func (t *Ticker) dripFromBase(r *world.Region, base cube.Pos, lava bool) {
	if k := t.kind(r, base.Side(cube.FaceUp)); k == KindHanging || k == KindTip {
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
		if k := t.kind(r, pos); k == KindHanging || k == KindTip {
			continue
		}
		switch t.kind(r, pos.Side(cube.FaceUp)) {
		case KindWater:
			return false, true
		case KindLava:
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
		if t.kind(r, pos) == KindCauldron && t.cauldrons.DripAccepts(r, pos, lava) {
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
		t.TickMagma(r, pos, block)
		return
	}
	if int(block) < len(t.kinds) && IsSpeleothem(t.kinds[block]) {
		t.tickDripstone(r, pos, block)
		return
	}
	if int(block) >= len(t.kinds) || t.kinds[block] != KindCauldron {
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
		if k := t.kind(r, pos); k == KindHanging || k == KindTip {
			return pos, true
		}
		if b, ok := r.Block(pos, 0); !ok || b != t.air {
			return pos, false
		}
	}
	return pos, false
}
