package farm

import (
	"maps"

	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Bone meal under water, from BDS 1.26.60:
//
//   - Short seagrass with a water block above grows tall.
//   - Sand, red sand, suspicious sand and gravel, dirt, coarse dirt, gravel and clay with water above grow the sea floor:
//     48 tries, each a walk of 1, 2 or 3 steps from the block above (x and z each -1 to 1, y
//     -1 to 1 but 0 two times in 3 more), dropped where the block below is not such a floor
//     (suspicious gravel does not count) or
//     the block is not water. Where the walk ends, unless seagrass or a coral is there: one in
//     8 tall seagrass, one in 8 a coral, one in 8 a coral fan, else seagrass; with no water
//     above never the tall one, and one in 7 each of the others.
const (
	seabedTries   = 48
	seabedTryStep = 16
	// seabedKinds is the draw of what grows; without room for tall seagrass it is one shorter.
	seabedKinds = 8
	seabedTall  = 0
	seabedCoral = 1
	seabedFan   = 2
)

// seabedFloors are the blocks that take bone meal, and whether the walk goes over them.
var seabedFloors = map[string]bool{
	blockname.Sand: true, blockname.RedSand: true, blockname.SuspiciousSand: true, blockname.SuspiciousGravel: false,
	blockname.Dirt: true, blockname.CoarseDirt: true, blockname.Gravel: true, blockname.Clay: true,
}

// seabedKit is the states bone meal grows under water, made once by NewTicker.
type seabedKit struct {
	// floors is each block (any state) that takes bone meal, and whether the walk goes over it.
	floors map[uint32]bool
	grass  [seagrassBottom + 1]uint32
	corals [len(liveCorals)]uint32
	fans   [len(liveCorals)]uint32
	// live is every state of the coral fans that are not dead, on the ground and on a wall.
	live map[uint32]bool
	// taken are the blocks nothing grows in: corals, dead ones too, and seagrass.
	taken map[uint32]bool
	// fences do not hold seagrass.
	fences map[uint32]bool
}

// liveCorals are the corals bone meal grows on the sea floor, plant and fan, in the order the
// draw counts them, and the fan each grows on a wall, which no bone meal makes.
var liveCorals = [...]struct{ plant, fan, wallFan string }{
	{blockname.TubeCoral, blockname.TubeCoralFan, blockname.TubeCoralWallFan},
	{blockname.BrainCoral, blockname.BrainCoralFan, blockname.BrainCoralWallFan},
	{blockname.BubbleCoral, blockname.BubbleCoralFan, blockname.BubbleCoralWallFan},
	{blockname.FireCoral, blockname.FireCoralFan, blockname.FireCoralWallFan},
	{blockname.HornCoral, blockname.HornCoralFan, blockname.HornCoralWallFan},
}

// newSeabedKit finds the sea floor's blocks.
func (t *Ticker) newSeabedKit() *seabedKit {
	b := t.blocks
	k := &seabedKit{floors: map[uint32]bool{}, live: map[uint32]bool{}, taken: map[uint32]bool{}, fences: map[uint32]bool{}}
	for id := range uint32(b.Count()) { //nolint:gosec // block counts fit
		if walk, ok := seabedFloors[b.Name(id)]; ok {
			k.floors[id] = walk
		}
		for _, c := range liveCorals {
			if name := b.Name(id); name == c.fan || name == c.wallFan {
				k.live[id] = true
			}
		}
		switch name := b.Name(id); {
		case blockfamily.Coral.Has(name):
			k.taken[id] = true
		case blockfamily.Fence.Has(name):
			k.fences[id] = true
		}
	}
	if id, ok := b.Block(blockname.Seagrass); ok {
		for name, half := range seagrassTypes {
			states := maps.Clone(b.States(id))
			states[statename.SeaGrassType] = name
			if st, ok := b.StateID(blockname.Seagrass, states); ok {
				k.grass[half] = st
				k.taken[st] = true
			}
		}
	}
	for i, c := range liveCorals {
		k.corals[i] = blockOrNone(b, c.plant)
		k.fans[i] = blockOrNone(b, c.fan)
	}
	return k
}

// fertilizeSeagrass is bone meal on seagrass: short seagrass with a water block above grows
// tall. True if it grew.
func (t *Ticker) fertilizeSeagrass(r *world.Region, pos cube.Pos, s stateInfo) bool {
	if s.facing != seagrassShort || !t.waterBlock(r, pos.Side(cube.FaceUp)) {
		return false
	}
	t.setTallSeagrass(r, pos)
	return true
}

// setTallSeagrass puts both halves before neighbours are told, so neither breaks.
func (t *Ticker) setTallSeagrass(r *world.Region, pos cube.Pos) {
	above, k := pos.Side(cube.FaceUp), t.seabedKit
	if !r.SetBlock(above, 0, k.grass[seagrassTop]) || !r.SetBlock(pos, 0, k.grass[seagrassBottom]) {
		return
	}
	r.UpdateNeighbours(above)
	r.UpdateNeighbours(pos)
}

// fertilizeSeabed is bone meal on a sea floor block at pos. True if something grew.
func (t *Ticker) fertilizeSeabed(r *world.Region, pos cube.Pos) bool {
	start := pos.Side(cube.FaceUp)
	if !t.water(r, start) {
		return false
	}
	grew := false
	for i := seabedTryStep; i < seabedTryStep+seabedTries; i++ {
		if at, ok := t.seabedWalk(r, start, i/seabedTryStep); ok && t.growOnSeabed(r, at) {
			grew = true
		}
	}
	return grew
}

// seabedWalk walks steps steps from at; ok is false if it left the sea floor or the water.
func (t *Ticker) seabedWalk(r *world.Region, at cube.Pos, steps int) (end cube.Pos, ok bool) {
	rng := t.rng(r)
	for range steps {
		at[0] += rng.IntN(3) - 1
		at[1] += (rng.IntN(3) - 1) * rng.IntN(3) / 2
		at[2] += rng.IntN(3) - 1
		below, ok := r.Block(at.Side(cube.FaceDown), 0)
		if !ok {
			return at, false
		}
		if !t.seabedKit.floors[below] || !t.waterBlock(r, at) {
			return at, false
		}
	}
	return at, true
}

// growOnSeabed grows seagrass, a coral or a coral fan at pos. True if it did.
func (t *Ticker) growOnSeabed(r *world.Region, pos cube.Pos) bool {
	k, rng := t.seabedKit, t.rng(r)
	if b, ok := r.Block(pos, 0); !ok || k.taken[b] {
		return false
	}
	kind := 0
	if t.waterBlock(r, pos.Side(cube.FaceUp)) {
		kind = rng.IntN(seabedKinds)
	} else {
		kind = rng.IntN(seabedKinds-1) + 1
	}
	place := k.grass[seagrassShort]
	switch kind {
	case seabedCoral:
		place = k.corals[rng.IntN(len(k.corals))]
	case seabedFan:
		place = k.fans[rng.IntN(len(k.fans))]
	}
	below, ok := r.Block(pos.Side(cube.FaceDown), 0)
	if !ok || !t.seagrassSurvives(r, pos, below, stateInfo{facing: seagrassShort}) {
		return false
	}
	if kind == seabedTall {
		t.setTallSeagrass(r, pos)
		return true
	}
	t.set(r, pos, place)
	return true
}
