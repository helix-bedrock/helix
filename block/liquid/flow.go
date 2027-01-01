package liquid

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// The current's push, from BDS 1.26.60's LiquidPhysicsSystem: items and mobs are
// pushed alike, only the boxes they look in differ.
const (
	// WaterPush and LavaPush are how strongly a current pushes each tick.
	WaterPush = 0.014
	LavaPush  = 0.0035
	// flowMinLength is the shortest flow vector BDS normalises.
	flowMinLength = 0.0001
	// fallingFlowDown is what a falling liquid beside a solid block adds downward, before the
	// vector is normalised.
	fallingFlowDown = 6
	// flowDepths is the depth step a neighbour one lower counts as.
	flowDepths = 8
	// FallingDepth is added to the depth of liquid that falls, so this and above is falling liquid.
	FallingDepth = 8
	// SourceDepth is the depth of a liquid's source block, the only one that fills its whole block.
	SourceDepth = 0
)

// BlockReader reads blocks; *world.Region is one.
type BlockReader interface {
	Block(pos cube.Pos, layer uint8) (uint32, bool)
}

// reader reads blocks for one flow or push. A region is read through cc, so the many reads
// close together skip the region's chunk map; other readers are read as they are.
type reader struct {
	br BlockReader
	r  *world.Region
	cc world.ChunkCache
}

// readerOf reads br, a region through a chunk cache.
func readerOf(br BlockReader) reader {
	if r, ok := br.(*world.Region); ok {
		return reader{r: r}
	}
	return reader{br: br}
}

// block is the block at pos on layer, as the reader's Block answers.
func (rd *reader) block(pos cube.Pos, layer uint8) (uint32, bool) {
	if rd.r != nil {
		return rd.r.CachedBlock(&rd.cc, pos, layer)
	}
	return rd.br.Block(pos, layer)
}

// Area is the blocks from Min to Max, both included.
type Area struct{ Min, Max cube.Pos }

// Covered is the blocks a box reaches into.
func Covered(b path.Box) Area {
	at := func(v behavior.Vec3) cube.Pos { return world.BlockAt(mgl32.Vec3{v.X, v.Y, v.Z}) }
	return Area{Min: at(b.Min), Max: at(b.Max)}
}

// depthOf returns the depth of a liquid of the given material at pos, as saved, and false if
// there is none. The second layer is read first, as BDS's liquid block lookup does.
func depthOf(blocks *registry.Blocks, r *reader, pos cube.Pos, material uint8) (int32, bool) {
	for _, layer := range [...]uint8{1, 0} {
		b, ok := r.block(pos, layer)
		if !ok || b == blocks.Air() {
			continue
		}
		if blocks.Properties(b).Material == material {
			depth, _ := blocks.States(b)[statename.LiquidDepth].(int32)
			return depth, true
		}
	}
	return 0, false
}

// flatDepth is a liquid's depth with falling counted as 0, as the flow does.
func flatDepth(depth int32) int32 {
	if depth >= FallingDepth {
		return 0
	}
	return depth
}

// solidAt reports whether layer 0 at pos has a solid material. BDS's "blocks motion" material
// flag is not in helix-data yet, so solid stands in for it.
func solidAt(blocks *registry.Blocks, r *reader, pos cube.Pos) bool {
	b, ok := r.block(pos, 0)
	return ok && blocks.Properties(b).SolidMaterial
}

// Flow is BDS's flow of the liquid of a material at pos (LiquidBlock's flow):
// towards shallower neighbours and neighbours with a drop below them, and down along solid
// walls when it falls. It is a unit vector, or zero. Stairs and slabs letting liquid through
// only on some sides are not ported.
func Flow(blocks *registry.Blocks, r BlockReader, pos cube.Pos, material uint8) mgl32.Vec3 {
	rd := readerOf(r)
	return flow(blocks, &rd, pos, material)
}

// flow is Flow read through r.
func flow(blocks *registry.Blocks, r *reader, pos cube.Pos, material uint8) mgl32.Vec3 {
	own, ok := depthOf(blocks, r, pos, material)
	depth := int32(-1)
	if ok {
		depth = flatDepth(own)
	}
	var f mgl32.Vec3
	// BDS looks at the sides clockwise from north.
	for _, s := range direction.Clockwise() {
		side := pos.Side(s)
		var step int32
		if n, same := depthOf(blocks, r, side, material); same {
			step = flatDepth(n) - depth
		} else if solidAt(blocks, r, side) {
			continue
		} else if n, below := depthOf(blocks, r, cube.Pos{side[0], side[1] - 1, side[2]}, material); below {
			// Falling liquid below the side counts as depth 0, as BDS reads it: water runs
			// towards a waterfall's edge.
			step = flatDepth(n) - depth + flowDepths
		} else {
			continue
		}
		to := cube.Pos{}.Side(s)
		f[0] += float32(to[0] * int(step))
		f[2] += float32(to[2] * int(step))
	}
	if ok && own >= FallingDepth {
		for _, s := range direction.Clockwise() {
			side := pos.Side(s)
			if solidAt(blocks, r, side) || solidAt(blocks, r, cube.Pos{side[0], side[1] + 1, side[2]}) {
				f = unitOrZero(f)
				f[1] -= fallingFlowDown
				break
			}
		}
	}
	return unitOrZero(f)
}

func unitOrZero(v mgl32.Vec3) mgl32.Vec3 {
	l := float32(math.Sqrt(float64(v.Dot(v))))
	if l < flowMinLength {
		return mgl32.Vec3{}
	}
	return v.Mul(1 / l)
}

// Push is the speed BDS's LiquidPhysicsSystem adds this tick to something whose box covers
// the blocks of lava and water: lava if any lava block is in lava, else water if any water
// block is in water, and only when one of those blocks, or a block at their sides, is not a
// source. The push follows the sum of their flows, at LavaPush or WaterPush. Zero for none.
// Items look in their whole box for both; mobs in two shrunk boxes.
func Push(blocks *registry.Blocks, br BlockReader, lava, water Area) mgl32.Vec3 {
	rd := readerOf(br)
	r := &rd
	for _, m := range [...]struct {
		material uint8
		strength float32
		area     Area
	}{{registry.MaterialLava, LavaPush, lava}, {registry.MaterialWater, WaterPush, water}} {
		var sum mgl32.Vec3
		found, flowing := false, false
		a := m.area
		for x := a.Min[0]; x <= a.Max[0]; x++ {
			for y := a.Min[1]; y <= a.Max[1]; y++ {
				for z := a.Min[2]; z <= a.Max[2]; z++ {
					at := cube.Pos{x, y, z}
					d, ok := depthOf(blocks, r, at, m.material)
					if !ok {
						continue
					}
					found = true
					flowing = flowing || d > 0 || flowingBeside(blocks, r, at, m.material)
					sum = sum.Add(flow(blocks, r, at, m.material))
				}
			}
		}
		if !found {
			continue
		}
		if flowing {
			return unitOrZero(sum).Mul(m.strength)
		}
		return mgl32.Vec3{}
	}
	return mgl32.Vec3{}
}

// flowingBeside reports whether a block at one of pos's four sides holds moving liquid. BDS
// does not look above or below: a waterfall landing on a source does not make it push.
func flowingBeside(blocks *registry.Blocks, r *reader, pos cube.Pos, material uint8) bool {
	for _, n := range [...]cube.Pos{
		{pos[0] + 1, pos[1], pos[2]}, {pos[0] - 1, pos[1], pos[2]},
		{pos[0], pos[1], pos[2] + 1}, {pos[0], pos[1], pos[2] - 1},
	} {
		if d, ok := depthOf(blocks, r, n, material); ok && d > 0 {
			return true
		}
	}
	return false
}

// MaterialAt is the material of the liquid at pos, 0 for none, and whether it is falling, in either block
// layer.
func MaterialAt(blocks *registry.Blocks, r *world.Region, pos cube.Pos) (material uint8, falling bool) {
	var cc world.ChunkCache
	return CachedMaterialAt(blocks, r, &cc, pos)
}

// CachedMaterialAt is MaterialAt, finding the chunk through cc first.
func CachedMaterialAt(blocks *registry.Blocks, r *world.Region, cc *world.ChunkCache, pos cube.Pos) (material uint8, falling bool) {
	material, depth := CachedDepthAt(blocks, r, cc, pos)
	return material, depth&FallingDepth != 0
}

// DepthAt is the material of the liquid at pos, 0 for none, and its depth (FallingDepth set when it falls), in
// either block layer.
func DepthAt(blocks *registry.Blocks, r *world.Region, pos cube.Pos) (material uint8, depth int32) {
	var cc world.ChunkCache
	return CachedDepthAt(blocks, r, &cc, pos)
}

// CachedDepthAt is DepthAt, finding the chunk through cc first.
func CachedDepthAt(blocks *registry.Blocks, r *world.Region, cc *world.ChunkCache, pos cube.Pos) (material uint8, depth int32) {
	for layer := uint8(0); layer < 2; layer++ {
		b, ok := r.CachedBlock(cc, pos, layer)
		if !ok {
			continue
		}
		m := blocks.Properties(b).Material
		if m == registry.MaterialWater || m == registry.MaterialLava {
			depth, _ = blocks.States(b)[statename.LiquidDepth].(int32)
			return m, depth
		}
	}
	return 0, 0
}
