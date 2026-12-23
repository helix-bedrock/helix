package drip

import (
	"maps"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Magma melting what sits on it, matching BDS 1.26.70:
//
//   - A magma block whose neighbour (any side) changes to water, flowing water, ice, an
//     icicle or a snow layer queues its tick in 160 to 319 ticks, unless one is waiting.
//     Water changing right above it is the bubble column's business instead (block/bubble).
//   - The tick, one time in eight, melts the block right above it: an icicle as its random
//     tick melts one in the light (the root piece stays), ice into water (in the Nether into
//     air, with the fizz sound and the water evaporating event), a snow layer one layer
//     lower (the last layer gives way to what it covered). Then it queues the next tick the
//     same way. When the roll fails, or nothing above melts, no tick follows.
//
// Lava and other heat sources do not melt icicles.
const (

	// magmaDelay and magmaSpread give the magma's tick delay: magmaDelay plus a random
	// number below magmaSpread.
	magmaDelay  = 160
	magmaSpread = 160
	// magmaOdds is the one-in-n chance a magma tick melts anything.
	magmaOdds = 8
	// materialWater is BDS's water MaterialType.
	materialWater = 5
)

// heat is what the magma melting reads of a block state.
type heat uint8

const (
	heatNone heat = iota
	heatMagma
	// heatWater is water or flowing water: it only wakes the magma.
	heatWater
	heatIce
	heatSnow
	// heatSnowBlock is a full snow block, which does not melt and keeps the layers under it.
	heatSnowBlock
	heatIcicle
)

// heatOf reads one state.
func heatOf(blocks *registry.Blocks, id uint32) heat {
	if attach.IsWater(blocks, id) {
		return heatWater
	}
	switch blocks.Name(id) {
	case blockname.Magma:
		return heatMagma
	case blockname.Ice:
		return heatIce
	case blockname.SnowLayer:
		return heatSnow
	case blockname.Snow:
		return heatSnowBlock
	case blockname.Icicle:
		return heatIcicle
	}
	return heatNone
}

// heatAt is the heat kind of the block at pos on layer 0.
func (t *Ticker) heatAt(r *world.Region, pos cube.Pos) (heat, uint32) {
	b, ok := r.Block(pos, 0)
	if !ok || int(b) >= len(t.heat) {
		return heatNone, 0
	}
	return t.heat[b], b
}

// magmaNeighbour is magma's neighborChanged: a neighbour that may melt, or water, wakes it.
// Water right above is the bubble column's, so it does not.
func (t *Ticker) magmaNeighbour(r *world.Region, pos, from cube.Pos, block uint32) {
	h, nb := t.heatAt(r, from)
	if from == pos.Side(cube.FaceUp) && t.blocks.Properties(nb).Material == materialWater {
		return
	}
	if h == heatNone || h == heatMagma || h == heatSnowBlock {
		return
	}
	t.queueMagma(r, pos, block)
}

// queueMagma queues the magma's tick unless one is already waiting.
func (t *Ticker) queueMagma(r *world.Region, pos cube.Pos, block uint32) {
	if r.HasScheduledTick(pos, block) {
		return
	}
	r.ScheduleTick(pos, block, magmaDelay+rand.Int32N(magmaSpread), 0) //nolint:gosec // gameplay delay, not a secret
}

// TickMagma is magma's queued tick: by chance it melts the block above and queues again.
func (t *Ticker) TickMagma(r *world.Region, pos cube.Pos, block uint32) {
	if rand.IntN(magmaOdds) != 0 { //nolint:gosec // gameplay chance, not a secret
		return
	}
	above := pos.Side(cube.FaceUp)
	h, b := t.heatAt(r, above)
	switch h {
	case heatIcicle:
		t.meltIcicle(r, above, b, IcicleMeltOf(meltLight, false, t.attached[b], isHanging(t.KindOfID(b))))
	case heatIce:
		t.meltIce(r, above, b)
	case heatSnow:
		t.thinSnow(r, above, b, 1)
	default:
		return
	}
	t.queueMagma(r, pos, block)
}

// meltIce turns ice into water, or in the Nether into air with the fizz.
func (t *Ticker) meltIce(r *world.Region, pos cube.Pos, block uint32) {
	into, ok := t.blocks.Block(blockname.Water)
	if r.Dimension().ID() == mcdb.Nether {
		into, ok = t.air, true
		r.Broadcast(pos, &packet.LevelSoundEvent{
			SoundType: packet.SoundEventFizz, ExtraData: -1,
			Position: mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + 0.5, float32(pos[2]) + 0.5},
		}, nil)
		r.Broadcast(pos, &packet.LevelEvent{
			EventType: packet.LevelEventParticlesEvaporateWater, EventData: int32(t.blocks.Hash(block)), //nolint:gosec // hashes are sent as int32
			Position: mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])},
		}, nil)
	}
	if ok && r.SetBlock(pos, 0, into) {
		r.UpdateNeighbours(pos)
	}
}

// thinSnow takes layers off a snow layer; when none is left it gives way to the block it covered
// (the extra layer), or air.
func (t *Ticker) thinSnow(r *world.Region, pos cube.Pos, block uint32, layers int32) {
	states := maps.Clone(t.blocks.States(block))
	height, _ := states[statename.Height].(int32)
	var into uint32
	if height >= layers {
		states[statename.Height] = height - layers
		id, ok := t.blocks.StateID(blockname.SnowLayer, states)
		if !ok {
			return
		}
		into = id
	} else {
		into = t.air
		if extra, ok := r.Block(pos, 1); ok && extra != t.air {
			into = extra
			r.SetBlock(pos, 1, t.air)
		}
	}
	if r.SetBlock(pos, 0, into) {
		r.UpdateNeighbours(pos)
	}
}

// Ice and snow layers melting beside a light, matching BDS 1.26.70 (measured at every light level):
// ice in its random tick when the block light in it is over 11 less what the ice takes off, snow by
// one layer for each level its block light is over 11. Sky light melts neither, nor does any light
// melt packed ice or snow blocks. A snow block on top keeps the layers below it, no other block does.
const lampMelts = 11

// melts reports whether block is ice or a snow layer, which light melts.
func (t *Ticker) melts(block uint32) bool {
	return int(block) < len(t.heat) && (t.heat[block] == heatIce || t.heat[block] == heatSnow)
}

// meltTick is the random tick of ice and snow layers.
func (t *Ticker) meltTick(r *world.Region, pos cube.Pos, block uint32) {
	light := int32(r.BlockLight(pos))
	if t.heat[block] == heatIce {
		if light > lampMelts-int32(t.blocks.Properties(block).LightDampening) {
			t.meltIce(r, pos, block)
		}
		return
	}
	if above, _ := t.heatAt(r, pos.Side(cube.FaceUp)); above != heatSnowBlock && light > lampMelts {
		t.thinSnow(r, pos, block, light-lampMelts)
	}
}
