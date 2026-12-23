package player

import (
	"encoding/binary"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/sculk"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// sculkRegion is the region in play as the spreader's level.
type sculkRegion struct {
	s *Host
	r *world.Region
}

// block is the layer 0 block at pos.
func (l *sculkRegion) Block(pos cube.Pos) (uint32, bool) { return l.r.Block(pos, 0) }

// ticking is sculk.Level's: whether the chunk of pos ticked this tick or the last.
func (l *sculkRegion) Ticking(pos cube.Pos) bool {
	recent, _ := l.r.ChunkTicked(mcdb.ChunkPos{int32(pos[0] >> 4), int32(pos[2] >> 4)}) //nolint:gosec // block X and Z fit int32 chunks
	return recent
}

// set puts b at pos as sculk.Level says.
func (l *sculkRegion) Set(pos cube.Pos, b uint32, neighbours bool) {
	sb := l.s.sculk
	cur, _ := l.r.Block(pos, 0)
	switch {
	case cur == sb.Water() && b != sb.Air() && b != sb.Water():
		l.r.SetBlock(pos, 1, sb.Water())
	case b == sb.Air():
		if w, ok := l.r.Block(pos, 1); ok && w == sb.Water() {
			l.r.SetBlock(pos, 1, sb.Air())
			b = sb.Water()
		}
	}
	if l.r.SetBlock(pos, 0, b) && neighbours {
		l.r.UpdateNeighbours(pos)
	}
}

// sturdy reports face f of b holds what clings to it.
func (l *sculkRegion) Sturdy(b uint32, f cube.Face) bool {
	return l.s.attach != nil && b != l.s.sculk.Air() && l.s.attach.Supports(b, f)
}

// regrowable is sculk.Level's.
func (l *sculkRegion) Regrowable(b uint32) bool {
	blocks := l.s.reg.Blocks
	switch blocks.Properties(b).Material {
	case registry.MaterialWater:
		return b == l.s.sculk.Water()
	case registry.MaterialLava:
		return false
	}
	if attach.IsFire(blocks, b) {
		return false
	}
	return l.s.game != nil && l.s.game.replaceables[blocks.Name(b)]
}

// replaceable is sculk.Level's.
func (l *sculkRegion) Replaceable(b uint32) bool {
	return l.s.sculk.Replaces(b)
}

// growth is sculk.Level's.
func (l *sculkRegion) Growth(b uint32) bool {
	name := l.s.reg.Blocks.Name(b)
	return name == blockname.SculkSensor || name == blockname.SculkShrieker
}

// sound is sculk.Level's.
func (l *sculkRegion) Sound(pos cube.Pos, name string, b uint32) {
	playSound(l.r, pos, l.s.blockSound(name, blockCenter(pos), b), nil)
}

// cursorEvent is sculk.Level's: a LevelEventGeneric to the players who have the cursor's chunk.
func (l *sculkRegion) CursorEvent(id int32, c sculk.Cursor) {
	l.r.Broadcast(c.Pos, &packet.LevelEventGeneric{EventID: id, SerialisedEventData: cursorEventData(id, c)}, nil)
}

// cursorEventData is a cursor event's compound tag as BDS sends it (network NBT, the compound's
// entries without its wrapper or end tag): x, y and z as ints, and for the charge event the
// charge and the faces ("facing") as shorts. Written by hand into one exact buffer so a tick of
// cursors does not build maps or run the NBT encoder.
func cursorEventData(id int32, c sculk.Cursor) []byte {
	b := make([]byte, 0, 48)
	b = appendNBTInt(b, "x", int32(c.Pos[0])) //nolint:gosec // block coordinates fit int32
	b = appendNBTInt(b, "y", int32(c.Pos[1])) //nolint:gosec // block coordinates fit int32
	b = appendNBTInt(b, "z", int32(c.Pos[2])) //nolint:gosec // block coordinates fit int32
	if id == packet.LevelEventSculkCharge {
		b = appendNBTShort(b, cursorChargeTag, int16(c.Charge)) //nolint:gosec // charge is at most 1000
		b = appendNBTShort(b, cursorFacingTag, int16(c.Faces))  //nolint:gosec // faces are -2 to 63
	}
	return b
}

// NBT tag types used by the cursor events.
const (
	// nbtTagShort is a 16-bit integer tag.
	nbtTagShort = 2
	// nbtTagInt is a 32-bit integer tag.
	nbtTagInt = 3
)

// appendNBTName appends a network NBT entry's type and name (varint length, then the bytes).
func appendNBTName(b []byte, tag byte, name string) []byte {
	b = append(b, tag)
	b = binary.AppendUvarint(b, uint64(len(name)))
	return append(b, name...)
}

// appendNBTInt appends a network NBT int entry: the value as a zigzag varint.
func appendNBTInt(b []byte, name string, v int32) []byte {
	return binary.AppendVarint(appendNBTName(b, nbtTagInt, name), int64(v))
}

// appendNBTShort appends a network NBT short entry: the value little endian.
func appendNBTShort(b []byte, name string, v int16) []byte {
	return binary.LittleEndian.AppendUint16(appendNBTName(b, nbtTagShort, name), uint16(v)) //nolint:gosec // two's complement bits
}
