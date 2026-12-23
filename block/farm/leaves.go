package farm

import (
	"strings"

	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Leaves decaying, matching BDS 1.26.70 (read in the code and measured on a server):
//
//   - A log, wood, stem or hyphae that is taken away or replaced by another block, by whatever does
//     it, sets update_bit on every leaves block within 4 blocks of it on each axis. Stripped ones do
//     not. A leaves block that goes sets it on those within 1.
//   - Only leaves with update_bit and without persistent_bit (which a player's have) do something in a
//     random tick, always: they look for a log or wood, stripped or not, that leaves of any kind
//     connect them to in at most 4 steps. With one, update_bit is cleared; without, they break with
//     their drops, which marks the leaves around them in turn.
//   - Near chunks that are not loaded nothing is marked, and marked leaves are taken as held.
//
// So leaves at rest, such as a generated forest's, take no random ticks at all.
const (
	// leavesReach is how many steps from leaves a log still holds them, and how far one that goes
	// marks leaves.
	leavesReach = 4
	// leavesNear is how far leaves that go mark others.
	leavesNear = 1
	// leavesSpan is the width of the cube the search for a log stays in.
	leavesSpan = 2*leavesReach + 1
	// strippedPrefix starts the name of the block a log is stripped to.
	strippedPrefix = identifier.Prefix + "stripped_"
)

// leafPart is one block state's part in leaves decaying.
type leafPart struct {
	// marks is how far around it leaves are marked when the block goes; 0 for not at all.
	marks uint8
	// holds is a log or wood, which leaves stay by; leaves is a block of leaves.
	holds, leaves bool
	// other is the same leaves with update_bit the other way round.
	other uint32
	// marked is whether update_bit is set.
	marked bool
}

// newLeafParts is every block state's part in leaves decaying. It gives the leaves that random
// ticks do something to their kind.
func (t *Ticker) newLeafParts() []leafPart {
	b := t.blocks
	parts := make([]leafPart, len(t.info))
	for id := range uint32(len(parts)) { //nolint:gosec // the registry's block count fits uint32
		name, p := b.Name(id), &parts[id]
		p.holds = blockfamily.Log.Has(name) || blockfamily.Wood.Has(name)
		if _, ok := b.Block(strippedPrefix + strings.TrimPrefix(name, identifier.Prefix)); ok {
			p.marks = leavesReach
		}
		states := b.States(id)
		bit, ok := states[statename.UpdateBit].(uint8)
		persistent, isLeaves := states[statename.PersistentBit].(uint8)
		if !ok || !isLeaves {
			continue
		}
		turned := make(map[string]any, len(states))
		for k, v := range states {
			turned[k] = v
		}
		turned[statename.UpdateBit] = 1 - bit
		if p.other, ok = b.StateID(name, turned); !ok {
			continue
		}
		p.leaves, p.marks, p.marked = true, leavesNear, bit != 0
		if p.marked && persistent == 0 {
			t.info[id].kind = kindLeaves
		}
	}
	return parts
}

// leafPart returns the part of block in leaves decaying.
func (t *Ticker) leafPart(block uint32) leafPart {
	if int(block) < len(t.leafParts) {
		return t.leafParts[block]
	}
	return leafPart{}
}

// BlockRemoved marks the leaves around a log or leaves that another kind of block took the place of:
// world.Config's BlockRemoved. Runs: owner of the region.
func (t *Ticker) BlockRemoved(r *world.Region, pos cube.Pos, old uint32) {
	reach := int(t.leafPart(old).marks)
	if reach == 0 || !boxLoaded(r, pos, reach+1) {
		return
	}
	var chunks world.ChunkCache
	for dx := -reach; dx <= reach; dx++ {
		for dy := -reach; dy <= reach; dy++ {
			for dz := -reach; dz <= reach; dz++ {
				at := pos.Add(cube.Pos{dx, dy, dz})
				b, ok := r.CachedBlock(&chunks, at, 0)
				if p := t.leafPart(b); ok && p.leaves && !p.marked {
					t.quietSet(r, at, p.other)
				}
			}
		}
	}
}

// leavesTick is the random tick of marked leaves: they stay when a log holds them, else they break.
func (t *Ticker) leavesTick(r *world.Region, pos cube.Pos, block uint32) {
	if !boxLoaded(r, pos, leavesReach+1) || t.leavesHeld(r, pos) {
		t.quietSet(r, pos, t.leafPart(block).other)
		return
	}
	if t.fall != nil && t.allowed(r, &Change{Kind: Fade, Pos: pos, Block: t.blocks.Air(), From: pos}) {
		t.fall(r, pos, block)
	}
}

// leavesHeld reports whether leaves lead from pos to a log in at most leavesReach steps. It goes
// outward step by step and reads each block once.
func (t *Ticker) leavesHeld(r *world.Region, pos cube.Pos) bool {
	const cells = leavesSpan * leavesSpan * leavesSpan
	var (
		seen   [cells]bool
		queue  [cells]cube.Pos
		chunks world.ChunkCache
	)
	index := func(at cube.Pos) int {
		d := at.Sub(pos)
		return ((d[0]+leavesReach)*leavesSpan+d[1]+leavesReach)*leavesSpan + d[2] + leavesReach
	}
	queue[0], seen[index(pos)] = pos, true
	from, to := 0, 1
	for range leavesReach {
		for end := to; from < end; from++ {
			for face := cube.FaceDown; face <= cube.FaceEast; face++ {
				at := queue[from].Side(face)
				i := index(at)
				if seen[i] {
					continue
				}
				seen[i] = true
				b, _ := r.CachedBlock(&chunks, at, 0)
				switch p := t.leafPart(b); {
				case p.holds:
					return true
				case p.leaves:
					queue[to] = at
					to++
				}
			}
		}
	}
	return false
}

// boxLoaded reports whether every chunk within reach blocks of pos is loaded in r. Reach is less than
// a chunk, so the corners' chunks are all there are.
func boxLoaded(r *world.Region, pos cube.Pos, reach int) bool {
	for _, x := range [2]int{pos[0] - reach, pos[0] + reach} {
		for _, z := range [2]int{pos[2] - reach, pos[2] + reach} {
			if !r.ChunkLoaded(mcdb.ChunkPos{int32(x >> 4), int32(z >> 4)}) { //nolint:gosec // block coordinates are 32-bit
				return false
			}
		}
	}
	return true
}
