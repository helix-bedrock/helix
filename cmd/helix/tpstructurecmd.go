package main

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/identifier"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command/vanilla"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// tpStructureCommand is the test command that sends the player to the nearest structure of a
// kind, found with /locate's search: /tpstructure <structure> [next]. Only with -testcmds.
const tpStructureCommand = "tpstructure"

// The reach of the search for a spot to stand in a structure: blocks out from its spot
// across and up or down.
const (
	tpStandAcross = 12
	tpStandUpDown = 10
	// netherRoof is how far below the Nether's top a surface search starts, under its
	// bedrock roof.
	netherRoof = 8
)

// tpVisits remembers, per player and structure, the structures /tpstructure already sent
// the player to, so "next" goes to one not seen yet. It lives as long as the server.
type tpVisits struct {
	// mu guards seen: commands of players on different regions run at once.
	mu sync.Mutex
	// seen maps a player and structure name to the start chunks of the structures
	// visited, in visit order.
	seen map[tpVisitKey][]mcdb.ChunkPos
}

// tpVisitKey is one player's visits to one kind of structure.
type tpVisitKey struct {
	// player is the player's UUID.
	player uuid.UUID
	// name is the structure name, with its namespace.
	name string
}

// list is a copy of the spots visited of a kind, or nil after a plain /tpstructure, which
// starts over.
func (v *tpVisits) list(k tpVisitKey, next bool) []mcdb.ChunkPos {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !next {
		delete(v.seen, k)
		return nil
	}
	return slices.Clone(v.seen[k])
}

// add records a visited structure.
func (v *tpVisits) add(k tpVisitKey, pos mcdb.ChunkPos) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.seen == nil {
		v.seen = map[tpVisitKey][]mcdb.ChunkPos{}
	}
	v.seen[k] = append(v.seen[k], pos)
}

// tpStructure runs /tpstructure <structure> [next]. The search and the reading of the
// terrain run off the tick; the player is moved on its own region when they are done.
func tpStructure(reg *registry.Registry, visits *tpVisits, p *player.Player, args []string) string {
	if len(args) == 0 {
		return "Use: /tpstructure <structure> [next]"
	}
	name, ok := vanilla.LocateStructureName(args[0])
	if !ok {
		return "Unknown structure " + args[0] + "."
	}
	next := len(args) > 1 && args[1] == commandword.Next
	dim := structureDimension(p, name)
	if dim == nil {
		return "No dimension of this server generates " + name + "."
	}
	key := tpVisitKey{player: p.UUID(), name: name}
	seen := visits.list(key, next)
	feet := p.Position()
	x, z := int32(feet[0]), int32(feet[2])
	if dim != p.Dimension() {
		// Another dimension: search from the same coordinates, scaled into the Nether.
		x, z = scaleTo(p.Host(), p.Dimension(), dim, x, z)
	}
	go func() {
		ls, ok := dim.LocateStructure(name, x, z, func(cx, cz int32) bool { return slices.Contains(seen, mcdb.ChunkPos{cx, cz}) })
		if !ok {
			p.Run(func(p *player.Player) { p.Message("No " + name + " found in reach.") })
			return
		}
		spot, how := standSpot(reg, dim, ls)
		visits.add(key, ls.Chunk)
		p.Run(func(p *player.Player) {
			p.Teleport(dim, mgl32.Vec3{float32(spot[0]) + 0.5, float32(spot[1]), float32(spot[2]) + 0.5}, p.Rotation())
			p.Message(fmt.Sprintf("Found %s at %d %d %d (%s); sent you to %d %d %d, %s.",
				name, ls.Pos[0], ls.Pos[1], ls.Pos[2], dimensionName(dim), spot[0], spot[1], spot[2], how))
		})
	}()
	if next {
		return fmt.Sprintf("Looking for the next %s (%d visited)...", name, len(seen))
	}
	return "Looking for the nearest " + name + "..."
}

// structureDimension is the dimension whose generator makes the structure: the player's
// own first, then the overworld, the Nether and the End.
func structureDimension(p *player.Player, name string) *world.Dimension {
	h := p.Host()
	for _, d := range []*world.Dimension{p.Dimension(), h.Overworld(), h.Nether(), h.End()} {
		if d != nil && slices.Contains(d.Structures(), name) {
			return d
		}
	}
	return nil
}

// scaleTo is block (x, z) of dimension from in dimension to: an eighth going into the
// Nether, eight times coming out of it, the same otherwise.
func scaleTo(h *player.Host, from, to *world.Dimension, x, z int32) (int32, int32) {
	switch {
	case to == h.Nether() && from != h.Nether():
		return x / 8, z / 8
	case from == h.Nether() && to != h.Nether():
		return x * 8, z * 8
	}
	return x, z
}

// dimensionName is the dimension's name for a message.
func dimensionName(d *world.Dimension) string {
	switch d.ID() {
	case mcdb.Nether:
		return "nether"
	case mcdb.End:
		return "the end"
	}
	return "overworld"
}

// standSpot is the feet position of a safe place to stand at a found structure, and how
// it was picked: in the structure, near its inside spot, for underground structures and
// those with one; on top of the ground or water above the located spot otherwise, or
// when nothing fits inside. The blocks are what the generator makes there.
func standSpot(reg *registry.Registry, dim *world.Dimension, ls world.LocatedStructure) (cube.Pos, string) {
	t := terrainReader{reg: reg, dim: dim, chunks: map[mcdb.ChunkPos]*chunk.Chunk{}}
	if ls.HasInside || ls.Underground {
		at := ls.Pos
		if ls.HasInside {
			at = ls.Inside
		}
		if pos, ok := t.nearestStand(at); ok {
			return pos, "inside it"
		}
	}
	for r := int32(0); r <= tpStandAcross; r++ {
		for dx := -r; dx <= r; dx++ {
			for dz := -r; dz <= r; dz++ {
				if max(abs32(dx), abs32(dz)) != r {
					continue
				}
				if pos, ok := t.surface(int32(ls.Pos[0])+dx, int32(ls.Pos[2])+dz); ok { //nolint:gosec // block coordinates fit
					return pos, "on the surface"
				}
			}
		}
	}
	top := dim.Range()[1] + 1
	return cube.Pos{ls.Pos[0], top, ls.Pos[2]}, "above the world (no safe spot found)"
}

// abs32 is |v|.
func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// terrainReader reads the generator's blocks of a dimension, generating each chunk once.
type terrainReader struct {
	// reg tells which blocks a player collides with.
	reg *registry.Registry
	// dim is the dimension read.
	dim *world.Dimension
	// chunks are the chunks generated so far.
	chunks map[mcdb.ChunkPos]*chunk.Chunk
}

// block is the block at (x, y, z) in layer 0, air outside the world or when the chunk
// fails to generate.
func (t *terrainReader) block(x, y, z int32) uint32 {
	r := t.dim.Range()
	if int(y) < r[0] || int(y) > r[1] {
		return t.reg.Blocks.Air()
	}
	pos := mcdb.ChunkPos{x >> 4, z >> 4}
	c, ok := t.chunks[pos]
	if !ok {
		var err error
		if c, err = t.dim.GenerateScratch(pos); err != nil {
			c = nil
		}
		t.chunks[pos] = c
	}
	if c == nil {
		return t.reg.Blocks.Air()
	}
	return c.Block(uint8(x&15), int16(y), uint8(z&15), 0) //nolint:gosec // local coordinates and heights fit
}

// solid reports whether a player collides with the block.
func (t *terrainReader) solid(id uint32) bool { return len(t.reg.Blocks.Properties(id).Collision) > 0 }

// liquid reports whether the block is water or lava, and lava.
func (t *terrainReader) liquid(id uint32) (liquid, lava bool) {
	name := t.reg.Blocks.Name(id)
	lava = strings.HasSuffix(name, identifier.Short(blockname.Lava))
	return lava || strings.HasSuffix(name, "water"), lava
}

// open reports whether a player's body fits in the block: nothing to collide with, no
// liquid.
func (t *terrainReader) open(x, y, z int32) bool {
	id := t.block(x, y, z)
	liquid, _ := t.liquid(id)
	return !liquid && !t.solid(id)
}

// standable reports whether feet at (x, y, z) stand on a solid block with room for the
// whole body.
func (t *terrainReader) standable(x, y, z int32) bool {
	below := t.block(x, y-1, z)
	if _, lava := t.liquid(below); lava || !t.solid(below) {
		return false
	}
	return t.open(x, y, z) && t.open(x, y+1, z)
}

// nearestStand is the standable feet position nearest to pos within the reach, searching
// shell by shell outward.
func (t *terrainReader) nearestStand(pos cube.Pos) (cube.Pos, bool) {
	px, py, pz := int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit
	for r := int32(0); r <= tpStandAcross; r++ {
		for dy := int32(0); dy <= min(r, tpStandUpDown); dy++ {
			for _, sy := range [2]int32{dy, -dy} {
				for dx := -r; dx <= r; dx++ {
					for dz := -r; dz <= r; dz++ {
						if max(abs32(dx), abs32(dz), abs32(sy)) != r {
							continue
						}
						if t.standable(px+dx, py+sy, pz+dz) {
							return cube.Pos{int(px + dx), int(py + sy), int(pz + dz)}, true
						}
					}
				}
				if dy == 0 {
					break
				}
			}
		}
	}
	return cube.Pos{}, false
}

// surface is the feet position on top of the column at (x, z): on its highest solid block
// or on top of the water over it, false over lava or the void.
func (t *terrainReader) surface(x, z int32) (cube.Pos, bool) {
	r := t.dim.Range()
	if t.dim.ID() == mcdb.Nether {
		// Under the bedrock roof: the highest cave floor.
		for y := int32(r[1]) - netherRoof; y > int32(r[0]); y-- { //nolint:gosec // heights fit
			if t.standable(x, y, z) {
				return cube.Pos{int(x), int(y), int(z)}, true
			}
		}
		return cube.Pos{}, false
	}
	for y := int32(r[1]); y > int32(r[0]); y-- { //nolint:gosec // heights fit
		id := t.block(x, y, z)
		liquid, lava := t.liquid(id)
		switch {
		case lava:
			return cube.Pos{}, false
		case liquid || t.solid(id):
			if t.open(x, y+1, z) && t.open(x, y+2, z) {
				return cube.Pos{int(x), int(y + 1), int(z)}, true
			}
			return cube.Pos{}, false
		}
	}
	return cube.Pos{}, false
}

// tpStructureNames are the names /tpstructure suggests: /locate's structures, without the
// minecraft: prefix.
func tpStructureNames() []string {
	names := make([]string, 0, len(vanilla.LocateStructures()))
	for _, n := range vanilla.LocateStructures() {
		names = append(names, identifier.Short(n))
	}
	return names
}
