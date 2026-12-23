package structure

import (
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/world/mcdb"
)

// Request is one load of a saved structure that is not finished: it waits until its whole area
// is loaded and ticking, or it is being placed over time. It is saved with the world under its
// own level key (Key) in BDS's format, so a restart loses neither.
type Request struct {
	// ID tells requests apart and ends the level key.
	ID uuid.UUID
	// Dimension is where the structure goes.
	Dimension mcdb.Dimension
	// Name is the saved structure's full name; it is looked up again when the area is ready.
	Name string
	// At is the placed box's lowest corner.
	At [3]int32
	// Size is the structure's own size, before the turn.
	Size [3]int32
	// Turn is the rotation and mirror.
	Turn Turn
	// IncludeEntities and IncludeBlocks are what is placed.
	IncludeEntities, IncludeBlocks bool
	// Waterlogged keeps the water already in the cells. BDS does not save it; the key is
	// Helix's own, and BDS ignores it.
	Waterlogged bool
	// Integrity is the percent of cells placed, 0 to 100, picked with Seed.
	Integrity float32
	// Seed picks the cells integrity leaves out.
	Seed uint32
	// AnimationMode is protocol.AnimationModeNone, AnimationModeLayers or
	// AnimationModeBlocks; AnimationSeconds is how long an animated load takes.
	AnimationMode    uint8
	AnimationSeconds float32
	// Running is set once an animated load started placing.
	Running bool
	// QueuedAt is the world tick a running load started at.
	QueuedAt int64
	// Placed is how many cells of a running load had their turn.
	Placed int32
}

// Repeats reports whether o, which has not started, asks for what r asks for, but for which cells
// the integrity leaves out.
func (r *Request) Repeats(o *Request) bool {
	a, b := *r, *o
	a.ID, a.Seed = b.ID, b.Seed
	return !a.Running && a == b
}

// The keys of a saved request, as BDS spells them.
const (
	tagActionType       = "ActionType"
	tagAllowNonTicking  = "AllowNonTickingChunks"
	tagAnimate          = "AnimatePlacement"
	tagAnimationMode    = "AnimationMode"
	tagAnimationSeconds = "AnimationSeconds"
	tagAreaType         = "AreaType"
	tagIncludeBlocks    = "IncludeBlocks"
	tagIncludeEntities  = "IncludeEntities"
	tagIntegrity        = "Integrity"
	tagIntegritySeed    = "IntegritySeed"
	tagListType         = "ChunkRequestListType"
	tagMaxX             = "MaxX"
	tagMaxZ             = "MaxZ"
	tagMinX             = "MinX"
	tagMinZ             = "MinZ"
	tagMirror           = "Mirror"
	tagName             = "Name"
	tagPlaced           = "BlocksPlaced"
	tagQueuedAt         = "TickQueued"
	tagRotation         = "Rotation"
	tagWaterlogged      = "Waterlogged"
)

// Keys of three numbers each, x, y and z.
var (
	tagsOffset = [3]string{"OffsetX", "OffsetY", "OffsetZ"}
	tagsPos    = [3]string{"PosX", "PosY", "PosZ"}
	tagsSize   = [3]string{"SizeX", "SizeY", "SizeZ"}
)

// Values of ActionType, AreaType and ChunkRequestListType for a structure load.
const (
	// actionPlaceStructure is the action of a waiting structure load; the others run functions.
	actionPlaceStructure uint8 = 2
	// areaBox is an area given as a box of chunks.
	areaBox uint8 = 0
	// listWaiting is the list of requests whose chunks are not all loaded.
	listWaiting uint8 = 0
)

// ErrOtherAction is a waiting request that is not a structure load. It belongs to another
// system and stays in the world as it is.
var ErrOtherAction = errors.New("structure: request of another action")

// RequestPrefixes are what the level keys of a dimension's requests start with: the waiting
// ones, then the running ones.
func RequestPrefixes(dim mcdb.Dimension) [2]string {
	return [2]string{mcdb.LevelPrefixChunkLoadedRequest(dim), mcdb.LevelPrefixStructurePlacement(dim)}
}

// Key is the level key the request is saved under now; it changes when it starts running.
func (q *Request) Key() string {
	prefixes := RequestPrefixes(q.Dimension)
	if q.Running {
		return prefixes[1] + q.ID.String()
	}
	return prefixes[0] + q.ID.String()
}

// Animated reports whether the load places over time.
func (q *Request) Animated() bool { return q.AnimationMode != 0 && q.AnimationSeconds > 0 }

// Chunks are the chunks the placed box touches, lowest and highest x and z.
func (q *Request) Chunks() (lo, hi mcdb.ChunkPos) {
	size := q.Turn.PlacedSize(q.Size)
	return mcdb.ChunkPos{q.At[0] >> 4, q.At[2] >> 4},
		mcdb.ChunkPos{(q.At[0] + size[0] - 1) >> 4, (q.At[2] + size[2] - 1) >> 4}
}

// Encode is the request's saved value.
func (q *Request) Encode() ([]byte, error) {
	m := map[string]any{
		tagQueuedAt: q.QueuedAt, tagPlaced: q.Placed, tagName: q.Name,
		tagIncludeEntities: q.IncludeEntities, tagIncludeBlocks: q.IncludeBlocks,
		tagRotation: q.Turn.Rotation, tagMirror: q.Turn.Mirror,
		tagAnimationMode: q.AnimationMode, tagAnimationSeconds: q.AnimationSeconds,
		tagIntegrity: q.Integrity, tagIntegritySeed: int32(q.Seed), //nolint:gosec // the seed's bits
		tagWaterlogged: q.Waterlogged,
	}
	for i := range 3 {
		m[tagsPos[i]], m[tagsSize[i]], m[tagsOffset[i]] = q.At[i], q.Size[i], int32(0)
	}
	if !q.Running {
		lo, hi := q.Chunks()
		m[tagActionType], m[tagAnimate] = actionPlaceStructure, q.Animated()
		m[tagAreaType], m[tagListType], m[tagAllowNonTicking] = areaBox, listWaiting, false
		m[tagMinX], m[tagMinZ], m[tagMaxX], m[tagMaxZ] = lo[0], lo[1], hi[0], hi[1]
	}
	return nbt.MarshalEncoding(m, nbt.LittleEndian)
}

// DecodeRequest reads a dimension's saved request; ErrOtherAction for one of another system.
func DecodeRequest(dim mcdb.Dimension, key string, value []byte) (*Request, error) {
	q := &Request{Dimension: dim}
	prefixes := RequestPrefixes(dim)
	id, waiting := strings.CutPrefix(key, prefixes[0])
	if !waiting {
		id, q.Running = strings.CutPrefix(key, prefixes[1])
	}
	var m map[string]any
	if err := nbt.UnmarshalEncoding(value, &m, nbt.LittleEndian); err != nil {
		return nil, fmt.Errorf("structure: request %q: %w", key, err)
	}
	if action, _ := m[tagActionType].(uint8); waiting && action != actionPlaceStructure {
		return nil, ErrOtherAction
	}
	var err error
	if q.ID, err = uuid.Parse(id); err != nil {
		return nil, fmt.Errorf("structure: request %q: %w", key, err)
	}
	var ok bool
	if q.Name, ok = m[tagName].(string); !ok {
		return nil, fmt.Errorf("structure: request %q: no name", key)
	}
	for i := range 3 {
		if q.At[i], ok = m[tagsPos[i]].(int32); !ok {
			return nil, fmt.Errorf("structure: request %q: no position", key)
		}
		q.Size[i], _ = m[tagsSize[i]].(int32)
	}
	flag := func(tag string) bool {
		v, _ := m[tag].(uint8)
		return v != 0
	}
	q.IncludeEntities, q.IncludeBlocks, q.Waterlogged = flag(tagIncludeEntities), flag(tagIncludeBlocks), flag(tagWaterlogged)
	q.Turn.Rotation, _ = m[tagRotation].(uint8)
	q.Turn.Mirror, _ = m[tagMirror].(uint8)
	q.AnimationMode, _ = m[tagAnimationMode].(uint8)
	q.AnimationSeconds, _ = m[tagAnimationSeconds].(float32)
	q.Integrity, _ = m[tagIntegrity].(float32)
	seed, _ := m[tagIntegritySeed].(int32)
	q.Seed = uint32(seed) //nolint:gosec // the seed's bits
	q.QueuedAt, _ = m[tagQueuedAt].(int64)
	q.Placed, _ = m[tagPlaced].(int32)
	return q, nil
}
