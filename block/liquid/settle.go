package liquid

import (
	"sync"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Settling is Helix's own rule, not BDS's: generation leaves water and lava
// beside open space (a lake cut by a cliff, a cave wall, an aquifer edge),
// and nothing ticks it until a player changes a block next to it. Liquids, a
// world.Settler, finds that liquid in every chunk that loads (new or saved,
// so chunks saved before this rule settle too) and queues its tick, so it
// flows as soon as the chunk ticks. Liquid that is already settled but
// looks open (the thin end of a flow) gets one tick that changes nothing.

// chunkEdge is the last local X or Z in a chunk.
const chunkEdge = 15

// settleSides are the sides liquid can move to: down and the four
// horizontal ones. Liquid never moves up.
func settleSides() [5]cube.Pos {
	return [5]cube.Pos{{0, -1, 0}, {-1, 0, 0}, {1, 0, 0}, {0, 0, -1}, {0, 0, 1}}
}

// Settle queues a tick for every liquid in col that the chunk alone shows can
// move, and returns the liquid on the chunk's edge whose way out is only into
// the neighbouring chunk, with Tick holding its delay. Runs: a loading
// worker, many at once.
func (l *Liquids) Settle(dim mcdb.Dimension, pos mcdb.ChunkPos, col *chunk.Column, edge []chunk.ScheduledBlockUpdate) []chunk.ScheduledBlockUpdate {
	c := col.Chunk
	queued := QueuedTicks(dim, pos, col)
	for i, sub := range c.Sub() {
		if !l.subHasLiquid(sub) {
			continue
		}
		baseY := c.SubY(int16(i)) //nolint:gosec // sub chunk counts fit int16
		edge = l.SettleSub(pos, col, sub, baseY, &queued, edge)
	}
	return edge
}

// queuedSet marks, one bit per block of a chunk, the positions its saved queue
// already ticks. A bit set instead of a map: generated terrain saves thousands
// of fluid ticks per chunk, and Settle runs on every chunk that loads.
type queuedSet struct {
	// bits holds a bit per block, by (y-minY)<<8 | z<<4 | x; nil when no tick waits.
	bits []uint64
	// chunkX and chunkZ are the chunk's position, minY and maxY its height range.
	chunkX, chunkZ, minY, maxY int
	// dim is the dimension the chunk is in, which sets how fast its lava runs.
	dim mcdb.Dimension
}

// QueuedTicks is the positions col's saved queue already ticks, so a loaded
// chunk's liquid is not queued twice.
func QueuedTicks(dim mcdb.Dimension, pos mcdb.ChunkPos, col *chunk.Column) queuedSet {
	r := col.Chunk.Range()
	q := queuedSet{dim: dim, chunkX: int(pos[0]), chunkZ: int(pos[1]), minY: r[0], maxY: r[1]}
	if len(col.ScheduledBlocks) == 0 {
		return q
	}
	q.bits = make([]uint64, ((r[1]-r[0]+1)<<8+63)/64)
	for _, u := range col.ScheduledBlocks {
		if u.Backlog != nil {
			for _, b := range u.Backlog.Blocks {
				if i, ok := q.index(b.Pos); ok && b.N > 0 && !b.Cancelled {
					q.bits[i>>6] |= 1 << (i & 63)
				}
			}
			continue
		}
		if i, ok := q.index(u.Pos); ok {
			q.bits[i>>6] |= 1 << (i & 63)
		}
	}
	return q
}

// index returns the bit of p, or false if p is outside the chunk.
func (q *queuedSet) index(p cube.Pos) (int, bool) {
	if p[0]>>4 != q.chunkX || p[2]>>4 != q.chunkZ || p[1] < q.minY || p[1] > q.maxY {
		return 0, false
	}
	return (p[1]-q.minY)<<8 | (p[2]&15)<<4 | p[0]&15, true
}

// has reports whether a saved tick waits at p.
func (q *queuedSet) has(p cube.Pos) bool {
	i, ok := q.index(p)
	return ok && q.bits != nil && q.bits[i>>6]&(1<<(i&63)) != 0
}

// subHasLiquid reports whether either layer of sub holds a liquid, from the
// palettes alone, so dry sub chunks are skipped.
func (l *Liquids) subHasLiquid(sub *chunk.SubChunk) bool {
	if sub.Empty() {
		return false
	}
	for _, layer := range sub.Layers() {
		p := layer.Palette()
		for i := range p.Len() {
			if _, ok := l.at(p.Value(uint16(i))); ok { //nolint:gosec // palette sizes fit uint16
				return true
			}
		}
	}
	return false
}

// subBlocks is one sub chunk's two layers read out whole, by the storage's index
// x<<8 | z<<4 | y, so SettleSub checks a block's sides by index instead of looking
// each one up through the palettes.
type subBlocks struct {
	// first and second are the runtime IDs of layer 0 and layer 1 (air when the
	// sub chunk has one layer).
	first, second [4096]uint32
}

// subBlocksPool holds subBlocks between Settle calls: 32 KB each, and Settle runs
// on many loading workers at once.
var subBlocksPool = sync.Pool{New: func() any { return &subBlocks{} }}

// readLayer writes every block of st into dst by storage index, unpacking the
// packed indices word by word.
func readLayer(dst *[4096]uint32, st *chunk.PalettedStorage) {
	pal := st.Palette()
	bits, words := st.Raw()
	if bits == 0 {
		v := pal.Value(0)
		for i := range dst {
			dst[i] = v
		}
		return
	}
	per, mask := 32/bits, uint32(1)<<bits-1
	n := uint32(pal.Len()) //nolint:gosec // palettes hold at most 4096 entries
	i := 0
	for _, w := range words {
		for k := 0; k < per && i < 4096; k++ {
			if j := w & mask; j < n {
				dst[i] = pal.Value(uint16(j))
			} else {
				dst[i] = pal.Value(0) // never with a checked storage; as At would not panic either
			}
			w >>= bits
			i++
		}
	}
}

// SettleSub runs Settle's check on every block of one sub chunk.
func (l *Liquids) SettleSub(pos mcdb.ChunkPos, col *chunk.Column, sub *chunk.SubChunk, baseY int16, queued *queuedSet, edge []chunk.ScheduledBlockUpdate) []chunk.ScheduledBlockUpdate {
	if lb, ok := l.uniformLiquid(sub); ok {
		return l.settleUniform(pos, col, sub, lb, baseY, queued, edge)
	}
	s := subBlocksPool.Get().(*subBlocks) //nolint:forcetypeassert // the pool makes only these
	defer subBlocksPool.Put(s)
	layers := sub.Layers()
	readLayer(&s.first, layers[0])
	if len(layers) > 1 {
		readLayer(&s.second, layers[1])
	} else {
		air := l.blocks.Air()
		for i := range s.second {
			s.second[i] = air
		}
	}
	for y := range uint8(16) {
		for x := range uint8(16) {
			for z := range uint8(16) {
				edge = l.settleMixed(pos, col, s, x, baseY+int16(y), z, queued, edge)
			}
		}
	}
	return edge
}

// settleMixed is SettleBlock reading sub chunk s: the same checks in the same order,
// with the sides inside the sub chunk read by index and the side below it from the
// chunk.
func (l *Liquids) settleMixed(pos mcdb.ChunkPos, col *chunk.Column, s *subBlocks, x uint8, y int16, z uint8, queued *queuedSet, edge []chunk.ScheduledBlockUpdate) []chunk.ScheduledBlockUpdate {
	ly := uint8(y & 15) //nolint:gosec // y&15 fits uint8
	idx := int(x)<<8 | int(z)<<4 | int(ly)
	air := l.blocks.Air()
	lb := s.second[idx]
	if lb == air {
		lb = s.first[idx]
	}
	i, ok := l.at(lb)
	if !ok {
		return edge
	}
	world := cube.Pos{int(pos[0])<<4 | int(x), int(y), int(pos[1])<<4 | int(z)}
	if queued.has(world) {
		return edge
	}
	delay := TickDelay(i.kind, queued.dim)
	if l.opensInSub(col.Chunk, s, i.kind, x, y, z, idx) {
		col.ScheduledBlocks = append(col.ScheduledBlocks, chunk.ScheduledBlockUpdate{Pos: world, Block: lb, Tick: col.Tick + int64(delay)})
		return edge
	}
	if x == 0 || x == chunkEdge || z == 0 || z == chunkEdge {
		edge = append(edge, chunk.ScheduledBlockUpdate{Pos: world, Block: lb, Tick: int64(delay)})
	}
	return edge
}

// opensInSub is opensInChunk for a block at storage index idx of sub chunk s, sides
// in the same order: below, west, east, north, south.
func (l *Liquids) opensInSub(c *chunk.Chunk, s *subBlocks, k Kind, x uint8, y int16, z uint8, idx int) bool {
	props := l.blocks.PropertyTable()
	if y&15 != 0 {
		if l.opensTo(props, k, s.first[idx-1], s.second[idx-1]) {
			return true
		}
	} else if int(y)-1 >= c.Range()[0] {
		if l.opensTo(props, k, c.Block(x, y-1, z, 0), c.Block(x, y-1, z, 1)) {
			return true
		}
	}
	if x > 0 && l.opensTo(props, k, s.first[idx-256], s.second[idx-256]) {
		return true
	}
	if x < chunkEdge && l.opensTo(props, k, s.first[idx+256], s.second[idx+256]) {
		return true
	}
	if z > 0 && l.opensTo(props, k, s.first[idx-16], s.second[idx-16]) {
		return true
	}
	return z < chunkEdge && l.opensTo(props, k, s.first[idx+16], s.second[idx+16])
}

// uniformLiquid returns the liquid state sub is made of when every block of it is that one
// state, with nothing on the second layer: the inside of a sea or a lake.
func (l *Liquids) uniformLiquid(sub *chunk.SubChunk) (uint32, bool) {
	layers := sub.Layers()
	if len(layers) == 0 || layers[0].Palette().Len() != 1 {
		return 0, false
	}
	for _, layer := range layers[1:] {
		if p := layer.Palette(); p.Len() != 1 || p.Value(0) != l.blocks.Air() {
			return 0, false
		}
	}
	lb := layers[0].Palette().Value(0)
	if _, ok := l.at(lb); !ok {
		return 0, false
	}
	return lb, true
}

// settleUniform is SettleSub for a sub chunk of one liquid state lb. Above its bottom row a
// block's sides inside the chunk are all lb, which a liquid never moves into, so only the
// bottom row is checked block by block; the rest only keeps its blocks on the chunk's side
// in edge, in SettleSub's order.
func (l *Liquids) settleUniform(pos mcdb.ChunkPos, col *chunk.Column, sub *chunk.SubChunk, lb uint32, baseY int16, queued *queuedSet, edge []chunk.ScheduledBlockUpdate) []chunk.ScheduledBlockUpdate {
	for x := range uint8(16) {
		for z := range uint8(16) {
			edge = l.SettleBlock(pos, col, sub, x, baseY, z, queued, edge)
		}
	}
	i, _ := l.at(lb)
	delay := int64(TickDelay(i.kind, queued.dim))
	for y := baseY + 1; y < baseY+16; y++ {
		for x := range uint8(16) {
			for z := range uint8(16) {
				if x != 0 && x != chunkEdge && z != 0 && z != chunkEdge {
					continue
				}
				world := cube.Pos{int(pos[0])<<4 | int(x), int(y), int(pos[1])<<4 | int(z)}
				if !queued.has(world) {
					edge = append(edge, chunk.ScheduledBlockUpdate{Pos: world, Block: lb, Tick: delay})
				}
			}
		}
	}
	return edge
}

// SettleBlock queues the liquid at local x, y, z if it can move inside the
// chunk, or keeps it in edge if it touches the chunk's side.
func (l *Liquids) SettleBlock(pos mcdb.ChunkPos, col *chunk.Column, sub *chunk.SubChunk, x uint8, y int16, z uint8, queued *queuedSet, edge []chunk.ScheduledBlockUpdate) []chunk.ScheduledBlockUpdate {
	lb := l.chunkLiquidAt(sub, x, uint8(y&15), z) //nolint:gosec // y&15 fits uint8
	i, ok := l.at(lb)
	if !ok {
		return edge
	}
	world := cube.Pos{int(pos[0])<<4 | int(x), int(y), int(pos[1])<<4 | int(z)}
	if queued.has(world) {
		return edge
	}
	delay := TickDelay(i.kind, queued.dim)
	if l.opensInChunk(col.Chunk, i.kind, x, y, z) {
		col.ScheduledBlocks = append(col.ScheduledBlocks, chunk.ScheduledBlockUpdate{Pos: world, Block: lb, Tick: col.Tick + int64(delay)})
		return edge
	}
	if x == 0 || x == chunkEdge || z == 0 || z == chunkEdge {
		edge = append(edge, chunk.ScheduledBlockUpdate{Pos: world, Block: lb, Tick: int64(delay)})
	}
	return edge
}

// chunkLiquidAt is liquidAt inside one sub chunk: the second layer if it
// holds anything, else layer 0.
func (l *Liquids) chunkLiquidAt(sub *chunk.SubChunk, x, y, z uint8) uint32 {
	if b := sub.Block(x, y, z, 1); b != l.blocks.Air() {
		return b
	}
	return sub.Block(x, y, z, 0)
}

// opensInChunk reports whether liquid k at local x, y, z has a side inside
// the chunk it can move into.
func (l *Liquids) opensInChunk(c *chunk.Chunk, k Kind, x uint8, y int16, z uint8) bool {
	r := c.Range()
	props := l.blocks.PropertyTable()
	for _, s := range settleSides() {
		nx, ny, nz := int(x)+s[0], int(y)+s[1], int(z)+s[2]
		if nx < 0 || nx > chunkEdge || nz < 0 || nz > chunkEdge || ny < r[0] {
			continue
		}
		b0 := c.Block(uint8(nx), int16(ny), uint8(nz), 0) //nolint:gosec // checked in range above
		b1 := c.Block(uint8(nx), int16(ny), uint8(nz), 1) //nolint:gosec // as above
		if l.opensTo(props, k, b0, b1) {
			return true
		}
	}
	return false
}

// SettleEdges queues the edge liquid Settle returned whose neighbour in the
// next chunk lets it move, and returns, in edge's array, the liquid whose
// neighbour is not loaded yet. Runs: owner of the region.
func (l *Liquids) SettleEdges(r *world.Region, edge []chunk.ScheduledBlockUpdate) []chunk.ScheduledBlockUpdate {
	if len(edge) == 0 {
		return edge
	}
	loaded := neighbourChunks(r, edge[0].Pos)
	if loaded == 0 {
		// Every side leads into a chunk that is not loaded: all stay unknown.
		return edge
	}
	waiting := edge[:0]
	// One chunk cache per side: every block of edge leads through a side into the same
	// neighbour chunk, so each side's reads stay in one chunk.
	var cc [4]world.ChunkCache
	for _, u := range edge {
		i, ok := l.at(u.Block)
		if !ok {
			continue
		}
		if outwardChunks(u.Pos)&loaded == 0 {
			waiting = append(waiting, u)
			continue
		}
		switch l.opensOutward(r, &cc, u.Pos, i.kind) {
		case outwardOpen:
			if r.HasScheduledTick(u.Pos, u.Block) {
				continue
			}
			r.ScheduleTick(u.Pos, u.Block, int32(u.Tick), 0) //nolint:gosec // delays are small
		case outwardUnknown:
			waiting = append(waiting, u)
		}
	}
	return waiting
}

// Bits of the four chunks beside a chunk, for neighbourChunks and outwardChunks.
const (
	sideWest uint8 = 1 << iota
	sideEast
	sideNorth
	sideSouth
)

// neighbourChunks returns the bits of the chunks beside pos's chunk that are loaded in r.
func neighbourChunks(r *world.Region, pos cube.Pos) uint8 {
	cx, cz := int32(pos[0]>>4), int32(pos[2]>>4) //nolint:gosec // block X and Z fit int32 chunks
	var m uint8
	if r.ChunkLoaded(mcdb.ChunkPos{cx - 1, cz}) {
		m |= sideWest
	}
	if r.ChunkLoaded(mcdb.ChunkPos{cx + 1, cz}) {
		m |= sideEast
	}
	if r.ChunkLoaded(mcdb.ChunkPos{cx, cz - 1}) {
		m |= sideNorth
	}
	if r.ChunkLoaded(mcdb.ChunkPos{cx, cz + 1}) {
		m |= sideSouth
	}
	return m
}

// outwardChunks returns the bits of the chunks pos's sides lead into, the ones
// opensOutward reads.
func outwardChunks(pos cube.Pos) uint8 {
	var m uint8
	switch pos[0] & 15 {
	case 0:
		m |= sideWest
	case chunkEdge:
		m |= sideEast
	}
	switch pos[2] & 15 {
	case 0:
		m |= sideNorth
	case chunkEdge:
		m |= sideSouth
	}
	return m
}

// outward is what a liquid's sides into the next chunk allow.
type outward uint8

const (
	outwardClosed outward = iota
	outwardOpen
	// outwardUnknown means a side's chunk is not loaded.
	outwardUnknown
)

// opensOutward reports whether liquid k at pos can move through a side that
// leaves its chunk. cc holds a chunk cache per horizontal side, in settleSides' order.
func (l *Liquids) opensOutward(r *world.Region, cc *[4]world.ChunkCache, pos cube.Pos, k Kind) outward {
	res := outwardClosed
	props := l.blocks.PropertyTable()
	sides := settleSides()
	for j, s := range sides[1:] {
		n := pos.Add(s)
		if n[0]>>4 == pos[0]>>4 && n[2]>>4 == pos[2]>>4 {
			continue
		}
		b0, ok := r.CachedBlock(&cc[j], n, 0)
		if !ok {
			res = outwardUnknown
			continue
		}
		b1, _ := r.CachedBlock(&cc[j], n, 1)
		if l.opensTo(props, k, b0, b1) {
			return outwardOpen
		}
	}
	return res
}

// opensTo reports whether liquid k could spread into a block holding b0 and
// b1 on its two layers: spreadTo's own checks, without changing anything. props is the
// block property table (Blocks.PropertyTable), read once by the caller.
func (l *Liquids) opensTo(props []registry.Properties, k Kind, b0, b1 uint32) bool {
	lb := b1
	if lb == l.blocks.Air() {
		lb = b0
	}
	var m uint8
	if int(lb) < len(props) {
		m = props[lb].Material
	}
	if m == registry.MaterialLava || m == l.liq[k].material {
		return false
	}
	if int(b0) >= len(props) {
		return true // as the zero Properties: neither blocking
	}
	p := &props[b0]
	if k == Lava {
		return !p.LavaBlocking
	}
	return p.LiquidReaction != registry.LiquidBlocking
}
