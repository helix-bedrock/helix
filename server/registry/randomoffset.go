package registry

import (
	"math/bits"

	"github.com/helix-bedrock/helix-data/blockname"
)

// RandomOffset is how far BDS 1.26.60 moves a block's shapes, by an amount picked from the
// block's x and z: up to Side either way on x and z, and up to Sink down.
type RandomOffset struct{ Side, Sink float32 }

// offsetSteps is how many amounts there are on each axis.
const offsetSteps = 16

// randomOffsets are the blocks with a random offset. Never changed.
var randomOffsets = offsetBlocks()

func offsetBlocks() map[string]RandomOffset {
	m := map[string]RandomOffset{}
	for _, n := range []string{
		blockname.Dandelion, blockname.GoldenDandelion, blockname.Poppy, blockname.BlueOrchid, blockname.Allium, blockname.AzureBluet, blockname.RedTulip, blockname.OrangeTulip,
		blockname.WhiteTulip, blockname.PinkTulip, blockname.OxeyeDaisy, blockname.Cornflower, blockname.LilyOfTheValley, blockname.WitherRose, blockname.Torchflower,
		blockname.OpenEyeblossom, blockname.ClosedEyeblossom, blockname.Sunflower, blockname.Lilac, blockname.TallGrass, blockname.LargeFern, blockname.RoseBush, blockname.Peony,
		blockname.PitcherPlant, blockname.Bamboo, blockname.BambooSapling, blockname.CrimsonRoots, blockname.WarpedRoots, blockname.NetherSprouts, blockname.HangingRoots,
		blockname.MangrovePropagule, blockname.TubeCoral, blockname.BrainCoral, blockname.BubbleCoral, blockname.FireCoral, blockname.HornCoral, blockname.DeadTubeCoral,
		blockname.DeadBrainCoral, blockname.DeadBubbleCoral, blockname.DeadFireCoral, blockname.DeadHornCoral, blockname.TubeCoralFan, blockname.BrainCoralFan,
		blockname.BubbleCoralFan, blockname.FireCoralFan, blockname.HornCoralFan, blockname.DeadTubeCoralFan, blockname.DeadBrainCoralFan,
		blockname.DeadBubbleCoralFan, blockname.DeadFireCoralFan, blockname.DeadHornCoralFan,
	} {
		m[n] = RandomOffset{Side: 0.25}
	}
	for _, n := range []string{blockname.ShortGrass, blockname.Fern, blockname.ShortDryGrass, blockname.TallDryGrass} {
		m[n] = RandomOffset{Side: 0.25, Sink: 0.2}
	}
	for _, n := range []string{blockname.PointedDripstone, blockname.SulfurSpike} {
		m[n] = RandomOffset{Side: 0.125}
	}
	return m
}

// RandomOffsetOf is the random offset of the named block; false without one.
func RandomOffsetOf(name string) (RandomOffset, bool) {
	o, ok := randomOffsets[name]
	return o, ok
}

// At is the offset of the block at x, z.
func (o RandomOffset) At(blockX, blockZ int) (x, y, z float32) {
	nx, ny, nz := offsetPicks(blockX, blockZ)
	return step(-o.Side, o.Side, nx), step(-o.Sink, 0, ny), step(-o.Side, o.Side, nz)
}

func step(lo, hi float32, n int) float32 {
	if lo >= hi {
		return 0
	}
	return lo + float32(n)*((hi-lo)/(offsetSteps-1))
}

// offsetPicks is which amount the block at x, z gets on each axis.
func offsetPicks(blockX, blockZ int) (x, y, z int) {
	h := 3129871*int64(int32(blockX)) ^ 116129781*int64(int32(blockZ))               //nolint:gosec // block positions fit
	seed := uint64(int64(int32(uint64(h*(42317861*h+11))>>16))) ^ 0x6A09E667F3BCC909 //nolint:gosec // BDS's bit mixing
	s0, s1 := mix64(seed), mix64(seed+0x9E3779B97F4A7C15)
	if s0 == 0 && s1 == 0 {
		s0, s1 = 0x9E3779B97F4A7C15, 0x6A09E667F3BCC909
	}
	var n [3]int
	for i := range n {
		v := bits.RotateLeft64(s0+s1, 17) + s0
		n[i] = int(v >> 60) // the top 4 bits: one of offsetSteps
		s1 ^= s0
		s0 = bits.RotateLeft64(s0, 49) ^ s1 ^ s1<<21
		s1 = bits.RotateLeft64(s1, 28)
	}
	return n[0], n[1], n[2]
}

func mix64(v uint64) uint64 {
	v = (v ^ v>>30) * 0xBF58476D1CE4E5B9
	v = (v ^ v>>27) * 0x94D049BB133111EB
	return v ^ v>>31
}

// ShiftedBoxes are a state's collision boxes at every offset of its block, worked out once.
type ShiftedBoxes struct {
	base  []Box
	boxes [offsetSteps * offsetSteps][]Box
}

// shiftBoxes is nil for a block without an offset or boxes. No block that collides sinks.
func shiftBoxes(name string, base []Box) *ShiftedBoxes {
	o, ok := randomOffsets[name]
	if !ok || len(base) == 0 {
		return nil
	}
	s := &ShiftedBoxes{base: base}
	for i := range s.boxes {
		x, z := step(-o.Side, o.Side, i/offsetSteps), step(-o.Side, o.Side, i%offsetSteps)
		for _, b := range base {
			s.boxes[i] = append(s.boxes[i], Box{b[0] + x, b[1], b[2] + z, b[3] + x, b[4], b[5] + z})
		}
	}
	return s
}

// CollisionAt is Collision as it is for the block at x, z: moved by its random offset, if it
// has one. Boxes put in place of vanilla's are not moved. Shared: never change the slice.
func (p *Properties) CollisionAt(x, z int) []Box {
	s := p.Shifted
	if s == nil || len(p.Collision) != len(s.base) || &p.Collision[0] != &s.base[0] {
		return p.Collision
	}
	nx, _, nz := offsetPicks(x, z)
	return s.boxes[nx*offsetSteps+nz]
}
