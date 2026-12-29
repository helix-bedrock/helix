package liquid

import (
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// horizontal are the four sides, in the order BDS spreads to them.
func horizontal(i int) cube.Face { return direction.Spread()[i&3] }

// opposite is the side opposite side i of horizontal.
func opposite(i int) int { return i ^ 1 }

// drop is how much a liquid's depth grows per block it spreads: 1 for
// water, 2 for lava, 1 for lava where it is ultra-warm (world.UltraWarm).
func drop(k Kind, dim mcdb.Dimension) int {
	if k == Lava && !world.UltraWarm(dim) {
		return 2
	}
	return 1
}

// tick is BDS's liquid tick at pos: the liquid's depth is worked out again
// from its neighbours (a source never changes), then it falls if it can,
// else it spreads sideways towards the nearest way down.
func (l *Liquids) tick(r *world.Region, pos cube.Pos, k Kind) {
	lq := &l.liq[k]
	inLayer0 := l.layerOf(r, pos, lq.typ) == 0
	depth := l.depthOf(r, pos, k)
	drop := drop(k, r.Dimension().ID())
	delay := TickDelay(k, r.Dimension().ID())
	unchanged := true
	if depth > 0 {
		newDepth := l.settle(r, pos, k, drop)
		if k == Lava && depth <= 7 && newDepth <= 7 && newDepth > depth && l.local(r).rng.IntN(4) != 0 {
			delay *= 4
		}
		if newDepth != depth {
			unchanged = false
			l.change(r, pos, k, newDepth, inLayer0, delay)
			depth = newDepth
		}
	}
	if unchanged {
		l.lavaUnderWater(r, pos)
	}
	l.flow(r, pos, k, depth, drop)
}

// InfiniteSources is how many water sources beside a cell make it a source, as BDS.
const InfiniteSources = 2

// settle is the depth the liquid at pos should have: one more than its
// shallowest neighbour, falling under liquid above, and a source where
// water has two sources beside it and something solid or a source under
// it. -1 when it should dry up.
func (l *Liquids) settle(r *world.Region, pos cube.Pos, k Kind, drop int) int {
	sources, shallowest := 0, -100
	for i := range 4 {
		d := horizontal(i)
		n := pos.Side(d)
		// As BDS, a neighbour feeds this block only through an open face of its own.
		if !l.crosses(r, n, noBlock, d.Opposite()) {
			continue
		}
		shallowest = l.shallower(r, n, k, shallowest, &sources)
	}
	depth := shallowest + drop
	if depth >= FallingDepth || shallowest < 0 {
		depth = -1
	}
	above := pos.Add(cube.Pos{0, 1, 0})
	aboveDepth := l.depthOf(r, above, k)
	if aboveDepth >= 0 {
		depth = aboveDepth
		if aboveDepth < FallingDepth {
			depth += FallingDepth
		}
	}
	if sources == 1 && aboveDepth == 0 {
		sources = InfiniteSources
	}
	if sources < InfiniteSources || k != Water {
		return depth
	}
	below := pos.Add(cube.Pos{0, -1, 0})
	if b, ok := r.Block(below, 0); ok && l.blocks.Properties(b).SolidMaterial {
		return 0
	}
	if l.depthOf(r, below, k) == 0 {
		return 0
	}
	return depth
}

// shallower is BDS's getHighest: the smaller of shallowest and the depth
// of liquid k at pos (falling liquid counts as 0), counting sources.
func (l *Liquids) shallower(r *world.Region, pos cube.Pos, k Kind, shallowest int, sources *int) int {
	d := l.depthOf(r, pos, k)
	if d < 0 {
		return shallowest
	}
	if d == 0 {
		*sources++
	}
	if d >= FallingDepth {
		d = 0
	}
	if shallowest < 0 || d < shallowest {
		return d
	}
	return shallowest
}

// change sets the liquid at pos to depth, or removes it below 0, and ticks
// it again after delay.
func (l *Liquids) change(r *world.Region, pos cube.Pos, k Kind, depth int, inLayer0 bool, delay int32) {
	air := l.blocks.Air()
	if depth < 0 {
		if inLayer0 {
			l.set(r, pos, 0, air)
			return
		}
		l.set(r, pos, 1, air)
		return
	}
	b, ok := l.Block(k, depth)
	if !ok {
		return
	}
	layer := uint8(1)
	if inLayer0 {
		layer = 0
	}
	if !l.set(r, pos, layer, b) {
		return
	}
	r.UpdateNeighbours(pos)
	r.ScheduleTick(pos, b, delay, 0)
}

// lavaUnderWater turns a lava source with water right above it into
// obsidian.
func (l *Liquids) lavaUnderWater(r *world.Region, pos cube.Pos) {
	b := l.liquidAt(r, pos)
	if i, ok := l.at(b); !ok || i.kind != Lava || i.flowing || i.depth != 0 {
		return
	}
	above, _ := r.Block(pos.Add(cube.Pos{0, 1, 0}), 0)
	if l.material(above) == registry.MaterialWater && l.obsidian != noBlock && l.allowed(r, Change{Kind: Form, Pos: pos, Block: l.obsidian, From: pos.Add(cube.Pos{0, 1, 0})}) {
		r.SetBlock(pos, 0, l.obsidian)
	}
}

// flow moves the liquid at pos of depth on: down if it can, where lava
// meeting water makes stone, else sideways, along the shortest ways down,
// when it is a source or rests on something it cannot fall through.
func (l *Liquids) flow(r *world.Region, pos cube.Pos, k Kind, depth, drop int) {
	below := pos.Add(cube.Pos{0, -1, 0})
	if below[1] >= r.Dimension().Range()[0] {
		if _, ok := r.Block(below, 0); ok {
			bm := l.material(l.liquidAt(r, below))
			if bm != registry.MaterialLava && bm != l.liq[k].material && !l.blocking(r, below, pos, cube.FaceUp) {
				if k == Lava {
					b0, _ := r.Block(below, 0)
					if bm == registry.MaterialWater || l.material(b0) == registry.MaterialBubbleColumn {
						if l.stone != noBlock && !l.allowed(r, Change{Kind: Form, Pos: below, Block: l.stone, From: pos}) {
							return
						}
						if l.stone != noBlock {
							l.set(r, below, 0, l.stone)
						}
						l.fizz(r, below)
						return
					}
				}
				d := depth
				if d < FallingDepth {
					d += FallingDepth
				}
				l.spreadTo(r, below, pos, cube.FaceUp, k, d)
				return
			}
		}
	}
	if depth < 0 || depth != 0 && !l.blocking(r, below, pos, cube.FaceUp) {
		return
	}
	if !l.opensSideways(r, pos, k) {
		return
	}
	var costs [4]int
	for i := range costs {
		costs[i] = noCost
		d := horizontal(i)
		n := pos.Side(d)
		if l.blocking(r, n, pos, d.Opposite()) || l.source(r, n, k) {
			continue
		}
		if !l.blocking(r, n.Add(cube.Pos{0, -1, 0}), pos, cube.FaceUp) {
			costs[i] = 0
			continue
		}
		reach := 1
		if here := l.depthOf(r, pos, k); here >= 5 && here <= 7 {
			reach = here - 3
		}
		costs[i] = l.slope(r, n, k, reach, i)
	}
	least := min(costs[0], costs[1], costs[2], costs[3])
	next := 1
	if depth < FallingDepth {
		next = depth + drop
	}
	if next >= FallingDepth {
		return
	}
	for i, c := range costs {
		if c == least {
			d := horizontal(i)
			l.spreadTo(r, pos.Side(d), pos, d.Opposite(), k, next)
		}
	}
}

// opensSideways reports whether any side of the liquid k at pos is one spreadTo would go
// on with. If none is, the ways down need no search: whichever side won, nothing would
// happen. That is every liquid inside a settled pool or sheet, most ticks of new chunks.
func (l *Liquids) opensSideways(r *world.Region, pos cube.Pos, k Kind) bool {
	for i := range 4 {
		d := horizontal(i)
		n := pos.Side(d)
		if _, ok := r.Block(n, 0); !ok {
			continue
		}
		m := l.material(l.liquidAt(r, n))
		if m != registry.MaterialLava && m != l.liq[k].material && !l.blocking(r, n, pos, d.Opposite()) {
			return true
		}
	}
	return false
}

// source reports whether a source of liquid k is at pos.
func (l *Liquids) source(r *world.Region, pos cube.Pos, k Kind) bool {
	return l.depthOf(r, pos, k) == 0
}

// slope is BDS's getSlopeDistance: how many blocks from pos the nearest
// way down is, looking up to the liquid's reach and never back the way it
// came; noCost if there is none.
func (l *Liquids) slope(r *world.Region, pos cube.Pos, k Kind, dist, from int) int {
	reach := waterSlopeReach
	if k == Lava {
		reach = lavaSlopeReach
	}
	best := noCost
	for i := range 4 {
		if i == opposite(from) {
			continue
		}
		d := horizontal(i)
		n := pos.Side(d)
		if l.blocking(r, n, pos, d.Opposite()) || l.source(r, n, k) {
			continue
		}
		if !l.blocking(r, n.Add(cube.Pos{0, -1, 0}), pos, cube.FaceUp) {
			return dist
		}
		if dist < reach {
			best = min(best, l.slope(r, n, k, dist+1, i))
		}
	}
	return best
}

// blocking is BDS's isWaterBlocking for a liquid moving into pos from the
// block at from, entering pos through its face toward from: true when the
// block at pos stops it. If lava is at from, the block's own lava rule
// decides, whatever liquid is moving; else its liquid reaction. Then, as
// BDS does, the block at pos must let liquid in through face and the block
// at from let it out through the opposite face (stairs and slabs close
// some faces). from need not be next to pos: the look below a way down
// tests the down face of the block the liquid is in, matching BDS.
func (l *Liquids) blocking(r *world.Region, pos, from cube.Pos, face cube.Face) bool {
	b, ok := r.Block(pos, 0)
	if !ok {
		return true
	}
	p := l.blocks.Properties(b)
	if l.material(l.liquidAt(r, from)) == registry.MaterialLava {
		if p.LavaBlocking {
			return true
		}
	} else if p.LiquidReaction == registry.LiquidBlocking {
		return true
	}
	return !l.crosses(r, pos, b, face) || !l.crosses(r, from, noBlock, face.Opposite())
}

// crosses reports whether liquid may cross face of the block at pos (layer
// 0), in or out, matching BDS: a face the state closes (Properties.
// LiquidClosed) never; a stair's side also not when the block beside its
// open front is the same stair turned so its back is that side, the corner
// a pair of stairs makes. b is the block at pos, or noBlock to read it.
func (l *Liquids) crosses(r *world.Region, pos cube.Pos, b uint32, face cube.Face) bool {
	if b == noBlock {
		var ok bool
		if b, ok = r.Block(pos, 0); !ok {
			return true
		}
	}
	p := l.blocks.Properties(b)
	if p.LiquidClosed&(1<<face) != 0 {
		return false
	}
	if !p.Stairs || face <= cube.FaceUp {
		return true
	}
	back, ok := stairBack(p.LiquidClosed)
	if !ok || face == back.Opposite() {
		return true
	}
	nb, ok := r.Block(pos.Side(back.Opposite()), 0)
	if !ok {
		return true
	}
	t, _ := l.blocks.Type(b)
	if nt, ok := l.blocks.Type(nb); !ok || nt != t {
		return true
	}
	nback, ok := stairBack(l.blocks.Properties(nb).LiquidClosed)
	return !ok || nback != face
}

// stairBack is the horizontal face a stair's LiquidClosed closes: its back.
// false when none is closed.
func stairBack(closed uint8) (cube.Face, bool) {
	for f := cube.FaceNorth; f <= cube.FaceEast; f++ {
		if closed&(1<<f) != 0 {
			return f, true
		}
	}
	return 0, false
}

// spreadTo is BDS's trySpreadTo: liquid k of depth flows into
// pos unless liquid of its kind or lava is there or the block stops it.
// Lava makes a block it flows into fizz; water pops a block whose reaction
// is popped (its drops thrown out, with no sound or particles, as BDS's
// spawnResources) and replaces it, replaces a broken one, and goes in the
// second layer of one with no reaction. A popped block in the second layer
// drops too. The liquid is ticked again after its delay.
func (l *Liquids) spreadTo(r *world.Region, pos, from cube.Pos, face cube.Face, k Kind, depth int) {
	if pos[1] < r.Dimension().Range()[0] {
		return
	}
	if _, ok := r.Block(pos, 0); !ok {
		return
	}
	m := l.material(l.liquidAt(r, pos))
	if m == registry.MaterialLava || m == l.liq[k].material || l.blocking(r, pos, from, face) {
		return
	}
	b, ok := l.Block(k, depth)
	if !ok || !l.allowed(r, Change{Kind: FlowInto, Pos: pos, Block: b, From: from}) {
		return
	}
	layer := uint8(0)
	if b0, _ := r.Block(pos, 0); b0 != l.blocks.Air() {
		switch reaction := l.blocks.Properties(b0).LiquidReaction; {
		case k == Lava:
			l.fizz(r, pos)
		case reaction == registry.LiquidPopped:
			l.pop(r, pos, b0)
		case reaction == registry.LiquidNoReaction:
			layer = 1
		}
		if b1, ok := r.Block(pos, 1); ok && b1 != l.blocks.Air() && l.blocks.Properties(b1).LiquidReaction == registry.LiquidPopped {
			l.pop(r, pos, b1)
		}
	}
	if !l.set(r, pos, layer, b) {
		return
	}
	r.ScheduleTick(pos, l.liq[k].states[0], TickDelay(k, r.Dimension().ID()), 0)
}

// pop throws out the drops of a block a liquid replaces.
func (l *Liquids) pop(r *world.Region, pos cube.Pos, block uint32) {
	if l.drops != nil {
		l.drops(r, pos, block)
	}
}

// solidifyAround checks a liquid at pos against its neighbours to the south,
// north, east, west and above, in BDS's order.
func (l *Liquids) solidifyAround(r *world.Region, pos cube.Pos, k Kind) {
	if k != Lava && (k != Water || l.brittleIce == noBlock) {
		return
	}
	for _, d := range [5]cube.Face{cube.FaceSouth, cube.FaceNorth, cube.FaceEast, cube.FaceWest, cube.FaceUp} {
		l.solidify(r, pos, pos.Side(d))
	}
}

// solidify is BDS's solidify: checks that come while another runs wait
// their turn, so lava turning to stone next to more lava is handled in
// order rather than nested.
func (l *Liquids) solidify(r *world.Region, pos, from cube.Pos) {
	loc := l.local(r)
	if loc.solidifying {
		loc.queue = append(loc.queue, solidifyCheck{pos, from})
		return
	}
	loc.solidifying = true
	l.solidifyOnce(r, pos, from)
	for len(loc.queue) > 0 {
		c := loc.queue[0]
		loc.queue = loc.queue[1:]
		l.solidifyOnce(r, c.pos, c.from)
	}
	loc.queue = loc.queue[:0]
	loc.solidifying = false
}

// solidifyOnce turns lava on layer 0 at pos into obsidian (a source) or
// cobblestone when water is beside or above it at from, and into basalt
// when from is blue ice and soul soil is under it. Water on layer 0 at pos,
// any depth, turns into brittle ice when from is blue ice beside it (not
// above), with no fizz, matching BDS 1.26.70.
func (l *Liquids) solidifyOnce(r *world.Region, pos, from cube.Pos) {
	b, ok := r.Block(pos, 0)
	i, isLiq := l.at(b)
	if !ok || !isLiq || from[1] < pos[1] {
		return
	}
	if i.kind == Water {
		if f, _ := r.Block(from, 0); from[1] != pos[1] || f != l.blueIce || l.blueIce == noBlock || l.brittleIce == noBlock {
			return
		}
		if l.allowed(r, Change{Kind: Form, Pos: pos, Block: l.brittleIce, From: from}) {
			l.set(r, pos, 0, l.brittleIce)
		}
		return
	}
	if i.kind != Lava {
		return
	}
	to := noBlock
	if l.material(l.liquidAt(r, from)) == registry.MaterialWater {
		to = l.obsidian
		if i.depth != 0 {
			to = l.cobble
		}
	} else if f, _ := r.Block(from, 0); f == l.blueIce && l.blueIce != noBlock {
		if under, _ := r.Block(pos.Add(cube.Pos{0, -1, 0}), 0); under == l.soulSoil {
			to = l.basalt
		}
	}
	if to == noBlock || !l.allowed(r, Change{Kind: Form, Pos: pos, Block: to, From: from}) {
		return
	}
	if l.set(r, pos, 0, to) {
		l.fizz(r, pos)
	}
}
