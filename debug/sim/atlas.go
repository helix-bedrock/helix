package sim

import (
	"encoding/binary"
	"errors"
	"log/slog"
	"math"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/chunk"
)

const (
	// subChunkVersion is the version byte that leads a sub chunk sent to clients.
	subChunkVersion = 9
	// sectionSide is a sub chunk's side in blocks, sectionBlocks how many it holds.
	sectionSide   = 16
	sectionBlocks = sectionSide * sectionSide * sectionSide
)

// errSubChunk is a sub chunk payload that is not laid out as clients read it.
var errSubChunk = errors.New("sim: bad sub chunk payload")

// chunkKey is a chunk of one dimension, the dimension as clients number it.
type chunkKey struct{ dim, x, z int32 }

// sectionKey is a sub chunk of one dimension, y in sections.
type sectionKey struct{ dim, x, y, z int32 }

// chunk is the chunk the section is in.
func (k sectionKey) chunk() chunkKey { return chunkKey{k.dim, k.x, k.z} }

// atlas is what the bots of one process know of the world, from the chunks and block updates
// the server sent them. They share it, so 200 bots in one town keep its blocks once; each bot
// remembers on its own which chunks it was sent (crowdPlayer.have).
type atlas struct {
	// blocks and items are vanilla's, to read the IDs the server sends.
	blocks *registry.Blocks
	items  *registry.Items

	// mu guards the rest.
	mu sync.RWMutex
	// sections are the sub chunks known, nil for one that is all air; holders counts the bots that have a chunk, so it goes
	// with the last of them.
	sections map[sectionKey]*chunk.PalettedStorage
	holders  map[chunkKey]int
	// recipes are the network IDs of the shaped recipes by the recipes' names.
	recipes map[string]uint32
}

// newAtlas makes an empty atlas with vanilla's blocks and items.
func newAtlas(log *slog.Logger) (*atlas, error) {
	setup := registry.NewSetup(log, plugin.OwnerVanilla)
	if err := registry.Vanilla(setup); err != nil {
		return nil, err
	}
	reg, err := setup.Freeze()
	if err != nil {
		return nil, err
	}
	a := &atlas{
		blocks: reg.Blocks, items: reg.Items, sections: map[sectionKey]*chunk.PalettedStorage{},
		holders: map[chunkKey]int{}, recipes: map[string]uint32{},
	}
	return a, nil
}

// hold counts one more bot that has the chunk; release one less, and forgets its blocks with the last.
func (a *atlas) hold(k chunkKey) {
	a.mu.Lock()
	a.holders[k]++
	a.mu.Unlock()
}

// release is hold's end.
func (a *atlas) release(k chunkKey, sections protocolRange) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.holders[k]--; a.holders[k] > 0 {
		return
	}
	delete(a.holders, k)
	for y := sections.low; y <= sections.high; y++ {
		delete(a.sections, sectionKey{k.dim, k.x, y, k.z})
	}
}

// protocolRange is the lowest and highest section a client may be sent.
type protocolRange struct{ low, high int32 }

// clientSections are the sections of every dimension: the overworld's are the most.
func clientSections() protocolRange { return protocolRange{low: -4, high: 19} }

// air marks the sections of a chunk the server never sends, those above its highest block, as air.
func (a *atlas) air(k chunkKey, from int32) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for y := from; y <= clientSections().high; y++ {
		a.sections[sectionKey{k.dim, k.x, y, k.z}] = nil
	}
}

// put keeps a sub chunk as the server sent it, an empty payload for one that is all air.
func (a *atlas) put(k sectionKey, payload []byte) error {
	var st *chunk.PalettedStorage
	if len(payload) > 0 {
		var err error
		if st, err = a.decode(payload); err != nil {
			return err
		}
	}
	a.mu.Lock()
	if a.holders[k.chunk()] > 0 {
		a.sections[k] = st
	}
	a.mu.Unlock()
	return nil
}

// decode reads the first layer of a sub chunk payload: block state IDs in place of the
// network hashes. The second layer, water in blocks, changes nothing for a body.
func (a *atlas) decode(p []byte) (*chunk.PalettedStorage, error) {
	if len(p) < 4 || p[0] != subChunkVersion {
		return nil, errSubChunk
	}
	bits := int(p[3] >> 1)
	p = p[4:]
	words := make([]uint32, chunk.WordCount(bits))
	if len(p) < len(words)*4 {
		return nil, errSubChunk
	}
	for i := range words {
		words[i] = binary.LittleEndian.Uint32(p[i*4:])
	}
	p = p[len(words)*4:]
	count := int64(1)
	if bits != 0 {
		n := 0
		if count, n = binary.Varint(p); n <= 0 || count <= 0 || count > sectionBlocks {
			return nil, errSubChunk
		}
		p = p[n:]
	}
	values := make([]uint32, count)
	for i := range values {
		h, n := binary.Varint(p)
		if n <= 0 {
			return nil, errSubChunk
		}
		p = p[n:]
		values[i] = a.state(uint32(h))
	}
	return chunk.NewRawStorage(bits, words, values)
}

// state is the block state with a network hash, air for one vanilla does not have.
func (a *atlas) state(hash uint32) uint32 {
	id, ok := a.blocks.HashToRuntimeID(hash)
	if !ok {
		return a.blocks.Air()
	}
	return id
}

// set changes one block, if its section is known.
func (a *atlas) set(dim int32, pos protocol.BlockPos, state uint32) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if st := a.sections[sectionOf(dim, pos)]; st != nil {
		st.Set(byte(pos[0]&15), byte(pos[1]&15), byte(pos[2]&15), state)
	}
}

// sectionOf is the section a block is in.
func sectionOf(dim int32, pos protocol.BlockPos) sectionKey {
	return sectionKey{dim, pos[0] >> 4, pos[1] >> 4, pos[2] >> 4}
}

// block is the state at pos, air with known false in a section no bot was sent yet. Below and
// above the world there is air.
func (a *atlas) block(dim int32, pos protocol.BlockPos) (state uint32, known bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	k := sectionOf(dim, pos)
	st, known := a.sections[k]
	if st != nil {
		return st.At(byte(pos[0]&15), byte(pos[1]&15), byte(pos[2]&15)), true
	}
	all := clientSections()
	return a.blocks.Air(), known || k.y < all.low || k.y > all.high
}

// liquid reports whether a body at pos swims.
func (a *atlas) liquid(dim int32, pos protocol.BlockPos) bool {
	s, _ := a.block(dim, pos)
	name := a.blocks.Name(s)
	return name == blockname.Water || name == blockname.FlowingWater || name == blockname.Lava || name == blockname.FlowingLava
}

// blockAt is the block a point is in.
func blockAt(p mgl32.Vec3) protocol.BlockPos {
	return protocol.BlockPos{int32(math.Floor(float64(p[0]))), int32(math.Floor(float64(p[1]))), int32(math.Floor(float64(p[2])))}
}
