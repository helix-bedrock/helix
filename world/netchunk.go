package world

import (
	"weak"

	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// NetChunk is a chunk encoded for the client once and shared by every
// player who sees it. It never changes; a changed chunk gets a new one.
// It is made when a player first needs it, and goes when the last player who was
// told of it has asked for all its sub chunks, or soon after (netCache.keep): chunks and
// netCache point to it weakly.
//
// Chunks go out in BDS's sub-chunk request mode: LevelChunk carries the
// biomes, then the client asks for each sub chunk with SubChunkRequest.
// The packet fields follow a capture of BDS 1.26.60 sending chunks.
type NetChunk struct {
	pos    mcdb.ChunkPos
	dim    int32
	bottom int32 // absolute sub chunk Y of section 0
	level  *packet.LevelChunk
	subs   []netSub
	size   int
	// offered are the sections the client is told to ask for, a bit each from the bottom.
	offered uint64
}

// toldChunk is a chunk a client was told about.
type toldChunk struct {
	// nc is the chunk as the client was told of it, nil once it has asked for every sub chunk.
	nc *NetChunk
	// left are the sections it was offered and has not asked for yet (NetChunk.offered).
	left uint64
}

// told is nc as a client has it that asked for none of its sub chunks yet.
func told(nc *NetChunk) toldChunk { return toldChunk{nc: nc, left: nc.offered} }

// netSub is one sub chunk as SubChunk answers it.
type netSub struct {
	payload    []byte
	hmType     byte
	renderType byte
	// hm is the height map, only where hmType says the packet has one: a chunk keeps its
	// network form while it is loaded, and most sections are all ground or all air.
	hm *protocol.HeightMap
	// render is the render height map, only where it differs from hm: most
	// sections have no water in them.
	render *protocol.HeightMap
}

// netEntity is a block entity as its sub chunk's payload has it.
type netEntity struct {
	section int // the lowest Y of its sub chunk
	data    []byte
}

// encodeNetEntities encodes the client's view of block entities, keeping their order.
func encodeNetEntities(entities []chunk.BlockEntity) []netEntity {
	if len(entities) == 0 {
		return nil
	}
	out := make([]netEntity, 0, len(entities))
	for _, be := range entities {
		// A compound that cannot be encoded is left out; the block still shows.
		if data, err := nbt.MarshalEncoding(be.Data, nbt.NetworkLittleEndian); err == nil {
			out = append(out, netEntity{section: be.Pos[1] &^ 15, data: data})
		}
	}
	return out
}

// columnHeights is a height for each column of a chunk, indexed by x | z<<4.
type columnHeights [256]int16

// encodeNetChunk encodes c, which must not change while this runs: pass a
// snapshot or a chunk no other goroutine has yet. entities come in the order they are sent.
func encodeNetChunk(pos mcdb.ChunkPos, dim mcdb.Dimension, c *chunk.Chunk, border []byte, entities []netEntity, light *lightTable) *NetChunk {
	r := c.Range()
	nc := &NetChunk{pos: pos, dim: int32(dim), bottom: int32(r[0] >> 4)} //nolint:gosec // dimension IDs and heights are small
	count := c.HighestFilledSubChunk()
	// Biomes, then the border map. Block entities go with their sub chunk.
	biomes, walls := chunk.EncodeBiomes(c, chunk.NetworkHashEncoding), netBorder(border)
	// An exact copy: appending to biomes would keep a quarter more for as long as the chunk is loaded.
	payload := append(append(make([]byte, 0, len(biomes)+len(walls)), biomes...), walls...)
	// BDS sends no sub chunks in the packet (count 0) and tells the
	// client how many to request, from the bottom, as the limit.
	nc.level = &packet.LevelChunk{
		Position: protocol.ChunkPos{pos[0], pos[1]}, Dimension: nc.dim,
		SubChunkLimit: protocol.Option(int32(count)), RawPayload: payload,
	}
	nc.size, nc.offered = len(payload), 1<<count-1
	var heights, render columnHeights
	for col := range heights {
		x, z := col&15, col>>4
		heights[col] = light.columnTop(c, x, z, lightStopsSky)
		render[col] = light.columnTop(c, x, z, lightStopsRender)
	}
	subs := c.Sub()
	nc.subs = make([]netSub, len(subs))
	for i := range subs {
		s := &nc.subs[i]
		s.payload = chunk.EncodeSubChunk(c, chunk.NetworkHashEncoding, i)
		for _, be := range entities {
			if int(c.SubY(int16(i))) == be.section { //nolint:gosec // few sections
				s.payload = append(s.payload, be.data...)
			}
		}
		nc.size += len(s.payload)
		base := int(c.SubY(int16(i))) //nolint:gosec // few sections
		kind, hm := subHeightMap(&heights, base)
		if s.hmType = kind; kind == protocol.HeightMapDataHasData {
			kept := hm // only a map the packet has is allocated
			s.hm = &kept
			nc.size += len(kept) * len(kept[0])
		}
		if s.setRender(&render, base); s.render != nil {
			nc.size += len(s.render) * len(s.render[0])
		}
	}
	return nc
}

// setRender sets the render height map of the section starting at Y base, as
// BDS sends it: "all copied" when it has data equal to the height map.
func (s *netSub) setRender(render *columnHeights, base int) {
	kind, hm := subHeightMap(render, base)
	s.renderType = kind
	if kind != protocol.HeightMapDataHasData {
		return
	}
	if s.hm != nil && hm == *s.hm {
		s.renderType = protocol.HeightMapDataAllCopied
		return
	}
	kept := hm
	s.render = &kept
}

// subHeightMap is the client's height map of the section starting at Y
// base: each column's height relative to it, -1 below and 16 above, and
// one of the "all too low/high" types when every column agrees.
func subHeightMap(heights *columnHeights, base int) (byte, protocol.HeightMap) {
	var hm protocol.HeightMap
	low, high := true, true
	for z := range 16 {
		for x := range 16 {
			rel := int(heights[x|z<<4]) - base
			switch {
			case rel < 0:
				rel, high = -1, false
			case rel > 15:
				rel, low = 16, false
			default:
				low, high = false, false
			}
			hm[z][x] = int8(rel) //nolint:gosec // -1..16
		}
	}
	switch {
	case low:
		return protocol.HeightMapDataTooLow, hm
	case high:
		return protocol.HeightMapDataTooHigh, hm
	}
	return protocol.HeightMapDataHasData, hm
}

// Pos is the chunk's position.
func (nc *NetChunk) Pos() mcdb.ChunkPos { return nc.pos }

// LevelChunk is the packet that announces the chunk. It is shared: do not
// change it.
func (nc *NetChunk) LevelChunk() *packet.LevelChunk { return nc.level }

// Size is about how many bytes the encoded chunk holds.
func (nc *NetChunk) Size() int { return nc.size }

// section is the bit of absolute sub chunk Y y in offered, 0 outside the chunk.
func (nc *NetChunk) section(y int32) uint64 {
	if y < nc.bottom || int(y-nc.bottom) >= len(nc.subs) {
		return 0
	}
	return 1 << (y - nc.bottom)
}

// entry answers a request for the sub chunk at absolute sub chunk Y y.
func (nc *NetChunk) entry(off protocol.SubChunkOffset, y int32) protocol.SubChunkEntry {
	e := protocol.SubChunkEntry{Offset: off}
	i := y - nc.bottom
	if i < 0 || int(i) >= len(nc.subs) {
		e.Result = protocol.SubChunkResultIndexOutOfBounds
		return e
	}
	s := &nc.subs[i]
	// BDS answers Success for every sub chunk, air ones included.
	e.Result, e.RawPayload = protocol.SubChunkResultSuccess, protocol.Option(s.payload)
	e.HeightMapType, e.RenderHeightMapType = s.hmType, s.renderType
	if s.hm != nil {
		e.HeightMapData = protocol.Option(*s.hm)
	}
	if s.render != nil {
		e.RenderHeightMapData = protocol.Option(*s.render)
	}
	return e
}

// netChunk returns the encoded chunk at pos if one is ready, starting an
// encode of a chunk of this region that has none.
func (r *Region) netChunk(pos mcdb.ChunkPos) *NetChunk {
	if c, ok := r.chunks[pos]; ok {
		nc := c.net.Value()
		if nc == nil {
			r.encode(c)
		}
		return nc
	}
	return r.d.cache.get(pos)
}

// encode has the network form of a chunk made, unless that is under way: at the end of this
// tick (startEncodes), so a chunk that changes every tick is still the same when the result
// comes back at the start of the next one.
func (r *Region) encode(c *Chunk) {
	if !c.encoding {
		c.encoding = true
		r.encodes = append(r.encodes, c)
	}
}

// startEncodes hands the chunks encode was called for in this tick to the workers.
func (r *Region) startEncodes() {
	for _, c := range r.encodes {
		if r.chunks[c.pos] == c {
			r.startEncode(c)
			continue
		}
		// Unloaded since: its save is on the way, and the load comes after it.
		c.encoding = false
		if r.d.waitedFor(c.pos) {
			r.d.poolLoad(c.pos, prioView, nil)
		}
	}
	clear(r.encodes)
	r.encodes = r.encodes[:0]
}

// startEncode makes the network form of c on a worker, from a snapshot, so the tick never
// waits for it.
func (r *Region) startEncode(c *Chunk) {
	d, pos := r.d, c.pos
	snap, version, ready := c.col.Chunk.Snapshot(), c.version, c.loadedNet
	var live []chunk.BlockEntity
	if ready == nil {
		live = c.networkBlockEntities()
	}
	border := c.col.Extra[borderTag]
	d.pool.do(pos, prioSend, func() {
		entities := ready
		if entities == nil {
			entities = encodeNetEntities(live)
		}
		nc := encodeNetChunk(pos, d.conf.Dim, snap, d.netBorderOf(border), entities, d.light)
		if !d.postAt(pos, func(o *Region) { o.encoded(c, nc, version) }) {
			d.encodedUnloaded(c, nc, version)
		}
	})
}

// encoded takes the network form a worker made of c as it was at version.
func (r *Region) encoded(c *Chunk, nc *NetChunk, version uint64) {
	switch cur, ok := r.chunks[c.pos]; {
	case !ok:
		r.d.encodedUnloaded(c, nc, version)
	case cur != c:
		// Reloaded meanwhile, with its own network form.
	case c.version != version || c.staleNet:
		c.staleNet, c.encoding = false, false
		if c.resendNet || r.d.wanted(c.pos) {
			r.encode(c) // changed again: encode the newer state
		}
	default:
		c.encoding, c.net = false, weak.Make(nc)
		r.publishNet(c.pos, nc)
		if c.resendNet {
			c.resendNet = false
			r.chunkPackets = append(r.chunkPackets, chunkPacket{chunk: c.pos, pk: nc.level, net: nc})
		}
	}
}
