// Package tickingarea holds the world's ticking areas, which /tickingarea adds and removes:
// boxes of chunks kept loaded and ticked with nobody near, saved with the world one level key
// each, as BDS keeps them.
//
// API: advanced (may change with Minecraft versions).
package tickingarea

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/world/mcdb"
)

// The limits of BDS's ticking areas.
const (
	// MaxAreas is the most areas a world has.
	MaxAreas = 10
	// MaxChunks is the most chunks one area covers.
	MaxChunks = 100
	// MaxRadius is the largest circle's radius, in chunks: (2r+1)^2 stays within MaxChunks.
	MaxRadius = 4
)

// KeyPrefix starts the level key of every saved area; the area's ID follows it.
const KeyPrefix = "tickingarea_"

// The tags of a saved area, as BDS writes them.
const (
	tagDimension = "Dimension"
	tagIsCircle  = "IsCircle"
	tagMaxX      = "MaxX"
	tagMaxZ      = "MaxZ"
	tagMinX      = "MinX"
	tagMinZ      = "MinZ"
	tagName      = "Name"
	tagPreload   = "Preload"
)

// Area is one ticking area: a box of chunks in a dimension.
type Area struct {
	// ID names the area's level key.
	ID uuid.UUID
	// Name is what commands call it.
	Name string
	// Dimension is the dimension it is in.
	Dimension mcdb.Dimension
	// MinX, MinZ, MaxX and MaxZ are the least corners of its first and last chunks, block
	// coordinates, as BDS saves them: multiples of 16.
	MinX, MinZ, MaxX, MaxZ int32
	// Circle is set for an area added as a circle; its box is the circle's square.
	Circle bool
	// Preload is set for an area that loads its chunks before it counts.
	Preload bool
}

// Key is the area's level key.
func (a Area) Key() string { return KeyPrefix + a.ID.String() }

// Chunks is the area's box in chunk coordinates: min X, min Z, max X, max Z.
func (a Area) Chunks() [4]int32 {
	return [4]int32{a.MinX >> 4, a.MinZ >> 4, a.MaxX >> 4, a.MaxZ >> 4}
}

// ChunkCount is how many chunks the area covers.
func (a Area) ChunkCount() int64 {
	c := a.Chunks()
	return int64(c[2]-c[0]+1) * int64(c[3]-c[1]+1)
}

// Contains reports whether the block column (x, z) is in the area's chunks.
func (a Area) Contains(x, z int32) bool {
	c := a.Chunks()
	return x>>4 >= c[0] && x>>4 <= c[2] && z>>4 >= c[1] && z>>4 <= c[3]
}

// Centre is the middle of a circle's centre chunk, block coordinates, and its radius in
// chunks, as BDS prints them.
func (a Area) Centre() (x, z, radius int32) {
	c := a.Chunks()
	r := (c[2] - c[0]) / 2
	return (c[0]+r)<<4 + 8, (c[1]+r)<<4 + 8, r
}

// Box is the area of the chunks between two block corners, any order.
func Box(x0, z0, x1, z1 int32) Area {
	return Area{MinX: min(x0, x1) >> 4 << 4, MinZ: min(z0, z1) >> 4 << 4, MaxX: max(x0, x1) >> 4 << 4, MaxZ: max(z0, z1) >> 4 << 4}
}

// Circle is the area of the chunks within radius chunks of the chunk of the block (x, z): a
// square of 2r+1 chunks a side, as BDS bounds it.
func Circle(x, z, radius int32) Area {
	a := Box(x-radius*16, z-radius*16, x+radius*16, z+radius*16)
	a.Circle = true
	return a
}

// Areas is the world's ticking areas. Safe for use by many goroutines at once.
type Areas struct {
	mu   sync.Mutex
	list []Area
	// changed has the IDs of the areas to save (true) or delete (false) at the next save.
	changed map[uuid.UUID]bool
}

// Load reads every saved area with read, which calls fn once for each key starting with
// KeyPrefix. An unreadable area is skipped and reported in the error; the others load.
func Load(read func(prefix string, fn func(key string, value []byte) bool) error) (*Areas, error) {
	s := &Areas{}
	if read == nil {
		return s, nil
	}
	var bad []string
	err := read(KeyPrefix, func(key string, value []byte) bool {
		a, err := decode(key, value)
		if err != nil {
			bad = append(bad, key)
			return true
		}
		s.list = append(s.list, a)
		return true
	})
	if err == nil && len(bad) > 0 {
		err = fmt.Errorf("tickingarea: unreadable %s", strings.Join(bad, ", "))
	}
	return s, err
}

// decode reads one saved area.
func decode(key string, value []byte) (Area, error) {
	id, err := uuid.Parse(strings.TrimPrefix(key, KeyPrefix))
	if err != nil {
		return Area{}, err
	}
	var m map[string]any
	if err := nbt.UnmarshalEncoding(value, &m, nbt.LittleEndian); err != nil {
		return Area{}, err
	}
	// BDS takes a record only with all of these, of these types.
	ints := [5]int32{}
	for i, tag := range []string{tagDimension, tagMinX, tagMinZ, tagMaxX, tagMaxZ} {
		v, ok := m[tag].(int32)
		if !ok {
			return Area{}, fmt.Errorf("tickingarea: %s: no %s", key, tag)
		}
		ints[i] = v
	}
	name, ok := m[tagName].(string)
	circle, ok2 := m[tagIsCircle].(uint8)
	if !ok || !ok2 {
		return Area{}, fmt.Errorf("tickingarea: %s: no name or shape", key)
	}
	preload, _ := m[tagPreload].(uint8)
	// Chunk-aligned, as saved: a value off the grid is floored to its chunk.
	return Area{
		ID: id, Name: name, Dimension: mcdb.Dimension(ints[0]),
		MinX: ints[1] >> 4 << 4, MinZ: ints[2] >> 4 << 4, MaxX: ints[3] >> 4 << 4, MaxZ: ints[4] >> 4 << 4,
		Circle: circle != 0, Preload: preload != 0,
	}, nil
}

// encode is the area's saved value.
func encode(a Area) ([]byte, error) {
	flag := func(on bool) uint8 {
		if on {
			return 1
		}
		return 0
	}
	m := map[string]any{
		tagDimension: int32(a.Dimension), tagIsCircle: flag(a.Circle),
		tagMinX: a.MinX, tagMinZ: a.MinZ, tagMaxX: a.MaxX, tagMaxZ: a.MaxZ, tagName: a.Name,
	}
	if a.Preload {
		m[tagPreload] = flag(true)
	}
	return nbt.MarshalEncoding(m, nbt.LittleEndian)
}

// All is every area, in the order they were added.
func (s *Areas) All() []Area {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.list)
}

// Len is how many areas the world has.
func (s *Areas) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.list)
}

// Named reports whether an area of the dimension is called name, case ignored.
func (s *Areas) Named(dim mcdb.Dimension, name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.list, func(a Area) bool { return a.Dimension == dim && strings.EqualFold(a.Name, name) })
}

// Covers reports whether one area of the dimension holds every chunk of the box from (minX, minZ) to
// (maxX, maxZ), in chunk coordinates.
func (s *Areas) Covers(dim mcdb.Dimension, minX, minZ, maxX, maxZ int32) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.list, func(a Area) bool {
		c := a.Chunks()
		return a.Dimension == dim && c[0] <= minX && c[1] <= minZ && c[2] >= maxX && c[3] >= maxZ
	})
}

// defaultName is what an area without a name of its own is called, before its number.
const defaultName = "Area"

// FreeName is the first default name no area of the dimension has: Area0, Area1, ...
func (s *Areas) FreeName(dim mcdb.Dimension) string {
	for i := 0; ; i++ {
		if n := defaultName + strconv.Itoa(i); !s.Named(dim, n) {
			return n
		}
	}
}

// Add adds a, with a new ID, and returns it.
func (s *Areas) Add(a Area) Area {
	a.ID = uuid.New()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = append(s.list, a)
	s.mark(a.ID, true)
	return a
}

// Remove removes the areas drop reports true for and returns them.
func (s *Areas) Remove(drop func(Area) bool) []Area {
	s.mu.Lock()
	defer s.mu.Unlock()
	var gone []Area
	s.list = slices.DeleteFunc(s.list, func(a Area) bool {
		if drop(a) {
			gone = append(gone, a)
			s.mark(a.ID, false)
			return true
		}
		return false
	})
	return gone
}

// SetPreload sets the preload flag of the areas match reports true for to on when set is
// true, and returns them as they are then.
func (s *Areas) SetPreload(match func(Area) bool, set, on bool) []Area {
	s.mu.Lock()
	defer s.mu.Unlock()
	var found []Area
	for i := range s.list {
		if !match(s.list[i]) {
			continue
		}
		if set && s.list[i].Preload != on {
			s.list[i].Preload = on
			s.mark(s.list[i].ID, true)
		}
		found = append(found, s.list[i])
	}
	return found
}

// mark records that the area with id is to be saved or deleted. Runs: under mu.
func (s *Areas) mark(id uuid.UUID, save bool) {
	if s.changed == nil {
		s.changed = map[uuid.UUID]bool{}
	}
	s.changed[id] = save
}

// Rewinding notes which areas the world's store may have, before the list is put back to what it was earlier. Call done
// after that: the next Save then writes every area there is and deletes the noted ones that are gone.
func (s *Areas) Rewinding() (done func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored := slices.Collect(maps.Keys(s.changed))
	for _, a := range s.list {
		stored = append(stored, a.ID)
	}
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, id := range stored {
			s.mark(id, false)
		}
		for _, a := range s.list {
			s.mark(a.ID, true)
		}
	}
}

// Dirty reports whether an area changed since the last Save.
func (s *Areas) Dirty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.changed) > 0
}

// Save writes the areas added and deletes the ones removed since the last Save, with the
// world's level key functions. What failed stays to be saved again.
func (s *Areas) Save(store func(key string, value []byte) error, del func(key string) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for id, save := range s.changed {
		key := KeyPrefix + id.String()
		var err error
		if i := slices.IndexFunc(s.list, func(a Area) bool { return a.ID == id }); save && i >= 0 {
			var v []byte
			if v, err = encode(s.list[i]); err == nil {
				err = store(key, v)
			}
		} else {
			err = del(key)
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		delete(s.changed, id)
	}
	if len(errs) > 0 {
		return fmt.Errorf("tickingarea: save: %w", errs[0])
	}
	return nil
}
