package player

import (
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
)

// BDS 1.26.60's search for a place to respawn around the world spawn: the respawn state
// machine (states 4 to 7) tries columns within the spawnradius game rule in a
// random order and checks each with. A column is walked down through leaves to
// the ground under them; one that only offers leaves to stand on, or a spot with leaves
// under the feet, is kept as a fallback and used once the nearby columns all fail. With
// nothing found the player comes back at the world spawn itself. A place with water at the
// feet is never taken while the search goes on; once every column has failed, the first with
// dry air above the water wins, then the first under water (read from BDS 1.21.3).
//
// Each column is walked down from the world spawn's Y, or from the column's top when that Y
// is outside the world (an unset spawn). With the spawnradius at 0, a flying player, or every
// column failed, BDS falls back to the world spawn itself: the spawn's own column, then up to
// 1089 random columns within 16 blocks of it, each climbed from the spawn's Y to its first
// two blocks of air, and with none of them safe the world spawn as it is. Only a survival
// player who is not flying is then moved down onto the ground under that place; any other
// player keeps its Y (the spawn's, or the column's first air) and falls from there. Every
// place is still walked down to find its ground and lifted out of blocks it is inside.
//
// Not ported: BDS waits for the chunks of the search to load; Helix skips columns whose
// chunk the player's region does not have. BDS seeds its order from the clock, so no two
// respawns pick in the same order there either. The "solid blocking" check at the feet
// (material solid and a block property bit) is left to the collision fit,
// which raises the player out of the same blocks; the first try at the world spawn's own
// column uses that same fit.

// Numbers of the search, BDS's.
const (
	// spawnRadiusCap is the largest spawnradius BDS uses.
	spawnRadiusCap = 256
	// spawnInnerRadius is the most the inner grid reaches around one outer cell.
	spawnInnerRadius = 8
	// spawnOuterStep is how far apart the outer grid's cells are, in blocks.
	spawnOuterStep = 32
	// fallbackRadius is the radius, in blocks, of the climbing search around the world spawn
	// once the normal search found nothing; BDS's, fixed whatever the spawnradius.
	fallbackRadius = 16
)

// noLeaf is the leaf top of a column without leaves.
const noLeaf = math.MinInt

// Materials the search looks at (BDS's MaterialType).
const (
	materialLeaves = 7
	materialPortal = 16
)

// unsafeRespawnBlocks are the blocks refuses besides portals and lava: magma
// (block property bit 22), sweet berry bushes (bits 22 and 27) and wither roses (by name).
var unsafeRespawnBlocks = map[string]bool{
	blockname.Magma: true, blockname.SweetBerryBush: true, blockname.WitherRose: true,
}

// spawnGrid matches BDS: the cells of a square of radius r visited once each in a
// random order, by a prime step from a random start.
type spawnGrid struct {
	r, n, step, start, next uint32
}

// newSpawnGrid starts a grid of radius r. Its step is the largest prime no more than 2r
// (2 for small squares).
func newSpawnGrid(r uint32) spawnGrid {
	n := (2*r + 1) * (2*r + 1)
	return spawnGrid{r: r, n: n, step: largestPrimeUpTo(2 * r), start: rand.Uint32N(n)} //nolint:gosec // gameplay randomness
}

// largestPrimeUpTo is the step rule of.
func largestPrimeUpTo(v uint32) uint32 {
	for ; v > 2; v-- {
		if isPrime(v) {
			return v
		}
	}
	return 2
}

func isPrime(v uint32) bool {
	for d := uint32(2); d*d <= v; d++ {
		if v%d == 0 {
			return false
		}
	}
	return true
}

// nextWithin returns the grid's next cell, scaled by scale and moved by base, whose distance
// from the spawn is within radius. False once every cell was given.
func (g *spawnGrid) nextWithin(base [2]int32, scale, radius int32) ([2]int32, bool) {
	side := 2*g.r + 1
	for g.next < g.n {
		idx := (g.start + g.step*g.next) % g.n
		g.next++
		x := base[0] + (int32(idx%side)-int32(g.r))*scale //nolint:gosec // small grid
		z := base[1] + (int32(idx/side)-int32(g.r))*scale //nolint:gosec // small grid
		if int64(x)*int64(x)+int64(z)*int64(z) <= int64(radius)*int64(radius) {
			return [2]int32{x, z}, true
		}
	}
	return [2]int32{}, false
}

// respawnSearch is one search's state: the radius and the leaf fallback.
type respawnSearch struct {
	// s is the host whose block registry the search reads.
	s *Host
	// r is the region the columns are read from; a column whose chunk it lacks is skipped.
	r *world.Region
	// spawn is the world spawn; its Y is where each column's walk down starts unless onTop.
	spawn cube.Pos
	// onTop is set when the world spawn's Y is outside the world (unset): each column then
	// starts at its own top instead.
	onTop bool
	// radius is the spawnradius game rule in blocks, capped; 0 skips the grid search.
	radius int32
	// raise is set when the fallback search may move a place down onto the ground under it, as
	// BDS does only for a survival player who is not flying. Unset, a place keeps its own Y
	// (the world spawn's, or the climbed column's first air) and is only lifted out of blocks.
	// The grid search always moves down onto the ground. It covers the first try at the base
	// itself; raiseCells covers the climbing search's columns.
	raise bool
	// raiseCells is raise for the columns of the climbing search. As BDS, it is off whenever the
	// player has a saved spawn point, so a player respawning around a blocked bed keeps the
	// height of the place above the bed and falls from there.
	raiseCells bool
	// leaf is the first place found standing on leaves, kept while hasLeaf: the grid search
	// uses it once an outer cell's columns all failed.
	leaf    cube.Pos
	hasLeaf bool
	// shallow is the first place found with water at the feet and none above them, kept
	// while hasShallow; deep the first with water at both. BDS rejects a place in water and
	// uses these, shallow first, only once every column has failed.
	shallow, deep       cube.Pos
	hasShallow, hasDeep bool
}

// worldRespawn is where a player without a bed or anchor respawns: a safe place within the
// spawn radius around the world spawn, as BDS looks for one. Eye position, as worldSpawn.
func (p *Player) worldRespawn(r *world.Region) mgl32.Vec3 {
	eyes, _ := p.worldSpawn()
	if r == nil {
		return eyes
	}
	spawn := p.s.level.Spawn
	rng := r.Dimension().Range()
	q := respawnSearch{s: p.s, r: r, spawn: cube.Pos{int(spawn[0]), int(spawn[1]), int(spawn[2])},
		onTop:  int(spawn[1]) < rng.Min() || int(spawn[1]) > rng.Max(),
		radius: min(max(p.s.rules().SpawnRadius, 0), spawnRadiusCap),
		raise:  p.GameMode() == GameModeSurvival && !p.Flying()}
	q.raiseCells = q.raise
	pos, ok := cube.Pos{}, false
	if q.radius > 0 && !p.Flying() {
		pos, ok = q.find()
	}
	if !ok {
		pos, ok = q.fallback()
	}
	if ok {
		return mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + eyeHeight, float32(pos[2]) + 0.5}
	}
	return eyes
}

// find is the grid search: it tries the outer cells in their order and the inner cells
// around each, and the leaf fallback once an outer cell's inner cells are used up. False
// when every column failed, for fallback to take over.
func (q *respawnSearch) find() (cube.Pos, bool) {
	inner := min(uint32(q.radius), spawnInnerRadius)            //nolint:gosec // radius is positive
	outer := newSpawnGrid(outerRadius(uint32(q.radius), inner)) //nolint:gosec // radius is positive
	for {
		base, ok := outer.nextWithin([2]int32{}, spawnOuterStep, q.radius)
		if !ok {
			return q.inWater()
		}
		if pos, ok := q.searchCell(base, inner); ok {
			return pos, true
		}
		if q.hasLeaf {
			return q.leaf, true
		}
	}
}

// searchCell tries the inner cells around one outer cell.
func (q *respawnSearch) searchCell(base [2]int32, inner uint32) (cube.Pos, bool) {
	cells := newSpawnGrid(inner)
	for {
		off, ok := cells.nextWithin(base, 1, q.radius)
		if !ok {
			return cube.Pos{}, false
		}
		if pos, ok := q.check(off[0], off[1]); ok {
			return pos, true
		}
	}
}

// outerRadius is the outer grid's radius: how many steps of twice the inner radius the
// spawn radius goes past the inner grid's reach.
func outerRadius(radius, inner uint32) uint32 {
	past := max(radius, spawnInnerRadius) - spawnInnerRadius
	step := 2 * inner
	if step == 0 {
		return 0
	}
	return (past + step - 1) / step
}

// start is the block the walk down of column x, z starts at: the world spawn's Y, or the
// column's top when that Y is unset. False if the column's chunk is not here.
func (q *respawnSearch) start(x, z int) (cube.Pos, bool) {
	if q.onTop {
		top, ok := q.surface(x, z)
		return cube.Pos{x, top, z}, ok
	}
	at := cube.Pos{x, q.spawn[1], z}
	_, ok := q.r.Block(at, 0)
	return at, ok
}

// check is for the column dx, dz from the spawn: the place to stand in it, if
// it is safe and not on leaves. A place on leaves becomes the fallback.
func (q *respawnSearch) check(dx, dz int32) (cube.Pos, bool) {
	at, ok := q.start(q.spawn[0]+int(dx), q.spawn[2]+int(dz))
	if !ok {
		return cube.Pos{}, false
	}
	feet, leafTop, ok := q.settle(at, true, true)
	if !ok {
		return cube.Pos{}, false
	}
	if q.water(feet) {
		// As BDS: a place in water is never taken while a dry one may still turn up.
		above := feet.Add(cube.Pos{0, 1, 0})
		switch {
		case !q.water(above) && !q.hasShallow:
			q.shallow, q.hasShallow = feet, true
		case q.water(above) && !q.hasDeep:
			q.deep, q.hasDeep = feet, true
		}
		return cube.Pos{}, false
	}
	if q.onLeaves(feet, leafTop) {
		if !q.hasLeaf {
			q.leaf, q.hasLeaf = feet, true
		}
		return cube.Pos{}, false
	}
	return feet, true
}

// settle is BDS's fix of one place: walk down from at to the ground, which must be found,
// then lift the player's box out of leaves and block shapes. With down the feet start on that
// ground; without it they start at at's own Y. throughLeaves is passed to ground. It also
// gives the column's leaf top.
func (q *respawnSearch) settle(at cube.Pos, down, throughLeaves bool) (feet cube.Pos, leafTop int, ok bool) {
	feet, leafTop, ok = q.ground(at, throughLeaves)
	if !ok {
		return cube.Pos{}, leafTop, false
	}
	if !down {
		feet = at
	}
	feet, ok = q.fit(feet)
	return feet, leafTop, ok
}

// fallback is where BDS respawns a player once the grid search is skipped or found nothing,
// and around a bed with no room to get up beside it: a safe place in the base's own column, else the first safe place of the climbing
// search within 16 blocks, else the world spawn as it is. Leaves under the feet reject a place
// here and water does not. False only when the spawn's column is not loaded here.
func (q *respawnSearch) fallback() (cube.Pos, bool) {
	base, ok := q.start(q.spawn[0], q.spawn[2])
	if !ok {
		return cube.Pos{}, false
	}
	if feet, ok := q.safe(base, q.raise); ok {
		return feet, true
	}
	grid := newSpawnGrid(fallbackRadius)
	for {
		off, ok := grid.nextWithin([2]int32{}, 1, fallbackRadius)
		if !ok {
			return base, true
		}
		at, ok := q.climb(cube.Pos{base[0] + int(off[0]), base[1], base[2] + int(off[1])})
		if !ok {
			continue
		}
		if feet, ok := q.safe(at, q.raiseCells); ok {
			return feet, true
		}
	}
}

// safe settles the player at at, moved down onto the ground only when down is set, and
// reports whether it stands there clear of leaves.
func (q *respawnSearch) safe(at cube.Pos, down bool) (cube.Pos, bool) {
	feet, leafTop, ok := q.settle(at, down, false)
	if !ok || q.onLeaves(feet, leafTop) {
		return cube.Pos{}, false
	}
	return feet, true
}

// climb goes up the column of from, starting one block above its Y (kept inside the world),
// to the first block that is air with air above it: BDS counts only air, so water, leaves
// and plants are climbed past. False if the column's chunk is not here or it has no such gap.
func (q *respawnSearch) climb(from cube.Pos) (cube.Pos, bool) {
	rng := q.r.Dimension().Range()
	air := q.s.reg.Blocks.Air()
	for at := (cube.Pos{from[0], max(from[1], rng.Min()+1) + 1, from[2]}); at[1] < rng.Max(); at[1]++ {
		b, ok := q.r.Block(at, 0)
		if !ok {
			return cube.Pos{}, false
		}
		if b != air {
			continue
		}
		if above, _ := q.r.Block(at.Add(cube.Pos{0, 1, 0}), 0); above == air {
			return at, true
		}
	}
	return cube.Pos{}, false
}

// water reports water at pos in either block layer, as BDS checks the block and its liquid
// layer.
func (q *respawnSearch) water(pos cube.Pos) bool {
	for layer := range uint8(2) {
		if b, ok := q.r.Block(pos, layer); ok && q.s.reg.Blocks.Properties(b).Material == registry.MaterialWater {
			return true
		}
	}
	return false
}

// inWater is the search's last resort once every column failed, as BDS: the first place with
// water only at the feet, else the first with water above them too; false with neither.
func (q *respawnSearch) inWater() (cube.Pos, bool) {
	switch {
	case q.hasShallow:
		return q.shallow, true
	case q.hasDeep:
		return q.deep, true
	}
	return cube.Pos{}, false
}

// surface is BDS's getAboveTopSolidBlock with water and leaves: the Y above the highest
// block of the column that is solid material, water or leaves. False if the column's chunk
// is not here.
func (q *respawnSearch) surface(x, z int) (int, bool) {
	rng := q.r.Dimension().Range()
	for y := rng.Max(); y >= rng.Min(); y-- {
		b, ok := q.r.Block(cube.Pos{x, y, z}, 0)
		if !ok {
			return 0, false
		}
		props := q.s.reg.Blocks.Properties(b)
		if props.SolidMaterial || props.Material == registry.MaterialWater || props.Material == materialLeaves {
			return y + 1, true
		}
	}
	return rng.Min(), true
}

// ground walks the column down from top: through leaves when throughLeaves is set,
// remembering the top of the first, to the first block with a collision box. A column that
// reaches something unsafe or the bottom stands on its leaves, if it had any. As BDS, only the
// grid search walks through leaves; the fallback search stops on them as on any block (their
// top still counts as the leaf top), and the leaf test then rejects the place.
func (q *respawnSearch) ground(top cube.Pos, throughLeaves bool) (feet cube.Pos, leafTop int, ok bool) {
	leafTop = noLeaf
	minY := q.r.Dimension().Range().Min()
	for at := top; at[1] >= minY; at[1]-- {
		b, _ := q.r.Block(at, 0)
		if q.unsafe(b) {
			break
		}
		props := q.s.reg.Blocks.Properties(b)
		if props.Material == materialLeaves {
			if leafTop == noLeaf {
				leafTop = at[1] + 1
			}
			if throughLeaves {
				continue
			}
			return cube.Pos{at[0], at[1] + 1, at[2]}, leafTop, true
		}
		if len(props.Collision) > 0 {
			return cube.Pos{at[0], at[1] + 1, at[2]}, leafTop, true
		}
	}
	if leafTop != noLeaf {
		return cube.Pos{top[0], leafTop, top[2]}, leafTop, true
	}
	return cube.Pos{}, leafTop, false
}

// unsafe is: portals, lava, magma, sweet berry bushes and wither roses.
func (q *respawnSearch) unsafe(b uint32) bool {
	props := q.s.reg.Blocks.Properties(b)
	return props.Material == materialPortal || props.Material == registry.MaterialLava ||
		unsafeRespawnBlocks[q.s.reg.Blocks.Name(b)]
}

// fit raises the player's box out of leaves and block shapes, as BDS steps it up. False if
// the box holds something unsafe, cannot rise or leaves the world.
func (q *respawnSearch) fit(feet cube.Pos) (cube.Pos, bool) {
	maxY := q.r.Dimension().Range().Max()
	for feet[1] <= maxY {
		lo, hi := respawnBox(feet)
		if q.boxHas(lo, hi, q.unsafe) {
			return cube.Pos{}, false
		}
		if q.boxHas(lo, hi, q.isLeaves) {
			feet[1]++
			continue
		}
		top, hit := q.shapeTop(lo, hi)
		if !hit {
			return feet, true
		}
		if top <= feet[1] {
			return cube.Pos{}, false
		}
		feet[1] = top
	}
	return cube.Pos{}, false
}

// respawnBox is the player's box standing at the centre of the block feet.
func respawnBox(feet cube.Pos) (lo, hi mgl32.Vec3) {
	cx, cz := float32(feet[0])+0.5, float32(feet[2])+0.5
	return mgl32.Vec3{cx - playerHalfWidth, float32(feet[1]), cz - playerHalfWidth},
		mgl32.Vec3{cx + playerHalfWidth, float32(feet[1]) + playerHeight, cz + playerHalfWidth}
}

func (q *respawnSearch) isLeaves(b uint32) bool {
	return q.s.reg.Blocks.Properties(b).Material == materialLeaves
}

// boxHas reports whether any block the box touches matches.
func (q *respawnSearch) boxHas(lo, hi mgl32.Vec3, match func(uint32) bool) bool {
	for x := floorInt(lo[0]); x <= floorInt(hi[0]); x++ {
		for y := floorInt(lo[1]); y < ceilInt(hi[1]); y++ {
			for z := floorInt(lo[2]); z <= floorInt(hi[2]); z++ {
				if b, ok := q.r.Block(cube.Pos{int(x), int(y), int(z)}, 0); ok && match(b) {
					return true
				}
			}
		}
	}
	return false
}

// shapeTop is the block Y the player must stand at to clear the highest block shape its box
// overlaps, and whether it overlaps any.
func (q *respawnSearch) shapeTop(lo, hi mgl32.Vec3) (int, bool) {
	top, hit := 0, false
	for x := floorInt(lo[0]); x <= floorInt(hi[0]); x++ {
		for y := floorInt(lo[1]); y < ceilInt(hi[1]); y++ {
			for z := floorInt(lo[2]); z <= floorInt(hi[2]); z++ {
				b, ok := q.r.Block(cube.Pos{int(x), int(y), int(z)}, 0)
				if !ok {
					continue
				}
				props := q.s.reg.Blocks.Properties(b)
				for _, box := range props.CollisionAt(int(x), int(z)) {
					if !boxOverlaps(box, x, y, z, lo, hi) {
						continue
					}
					if t := ceilInt(float32(y) + box[4]); !hit || int(t) > top {
						top, hit = int(t), true
					}
				}
			}
		}
	}
	return top, hit
}

// boxOverlaps reports whether a block shape at x, y, z overlaps the box lo..hi.
func boxOverlaps(box registry.Box, x, y, z int32, lo, hi mgl32.Vec3) bool {
	bx, by, bz := float32(x), float32(y), float32(z)
	return bx+box[0] < hi[0] && bx+box[3] > lo[0] &&
		by+box[1] < hi[1] && by+box[4] > lo[1] &&
		bz+box[2] < hi[2] && bz+box[5] > lo[2]
}

// onLeaves is BDS's leaf test after the fit: the block under the feet is leaves, or the
// column's leaves are at or under them.
func (q *respawnSearch) onLeaves(feet cube.Pos, leafTop int) bool {
	if leafTop != noLeaf && leafTop <= feet[1] {
		return true
	}
	b, ok := q.r.Block(cube.Pos{feet[0], feet[1] - 1, feet[2]}, 0)
	return ok && q.isLeaves(b)
}

func ceilInt(f float32) int32 {
	i := floorInt(f)
	if float32(i) < f {
		i++
	}
	return i
}
