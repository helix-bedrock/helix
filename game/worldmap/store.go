package worldmap

import (
	"errors"
	"log/slog"
	"math"
	"math/rand/v2"
	"strconv"
	"sync"

	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/dbkey"
	"github.com/helix-bedrock/world/mcdb"
)

// Store holds the maps loaded from the world and made since, by ID.
type Store struct {
	mu    sync.Mutex
	store mcdb.WorldStore
	log   *slog.Logger
	maps  map[int64]*Map
}

// NewStore holds the maps of the world whose level keys store has, nil for none.
func NewStore(store mcdb.WorldStore, log *slog.Logger) *Store {
	return &Store{store: store, log: log, maps: map[int64]*Map{}}
}

// Levels is where the maps are saved, nil when nowhere.
func (st *Store) Levels() mcdb.WorldStore {
	if st == nil {
		return nil
	}
	return st.store
}

// Len is how many maps are loaded.
func (st *Store) Len() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return len(st.maps)
}

// Key is a map's level key.
func Key(id int64) string { return dbkey.MapPrefix + strconv.FormatInt(id, 10) }

// ByID returns the map with an ID, loading it from the world; nil if there is none.
func (st *Store) ByID(id int64) *Map {
	if id == -1 || st == nil {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if d, ok := st.maps[id]; ok {
		return d
	}
	if st.store == nil {
		return nil
	}
	raw, err := st.store.LoadLevel(Key(id))
	if err != nil {
		if !errors.Is(err, mcdb.ErrNotFound) {
			st.log.Warn("load map", "id", id, "err", err)
		}
		return nil
	}
	d, err := decode(id, raw)
	if err != nil {
		st.log.Warn("load map", "id", id, "err", err)
		return nil
	}
	st.maps[id] = d
	return d
}

// Add stores a new map.
func (st *Store) Add(d *Map) {
	st.mu.Lock()
	st.maps[d.id] = d
	st.mu.Unlock()
}

// NewID is an ID no map has, rolled with rnd.
func (st *Store) NewID(rnd *rand.Rand) int64 {
	for {
		id := rnd.Int64N(math.MaxInt64)
		if st.ByID(id) == nil {
			return id
		}
	}
}

// Unsaved marks every map as changed again, for a caller that put them back to what they were earlier: the store has them
// as they were later.
func (st *Store) Unsaved() {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, d := range st.maps {
		d.mu.Lock()
		d.dirty = true
		d.mu.Unlock()
	}
}

// Save saves every map changed since it was last saved. Runs: anywhere.
func (st *Store) Save() {
	if st == nil || st.store == nil {
		return
	}
	st.mu.Lock()
	all := make([]*Map, 0, len(st.maps))
	for _, d := range st.maps {
		all = append(all, d)
	}
	st.mu.Unlock()
	for _, d := range all {
		d.mu.Lock()
		if !d.dirty {
			d.mu.Unlock()
			continue
		}
		raw, err := d.encode()
		d.dirty = false
		d.mu.Unlock()
		if err == nil {
			err = st.store.StoreLevel(Key(d.id), raw)
		}
		if err != nil {
			d.mu.Lock()
			d.dirty = true // the next save tries again
			d.mu.Unlock()
			st.log.Error("save map", "id", d.id, "err", err)
		}
	}
}

// Create makes a new map at a block, with its larger maps (BDS's createMapSavedData): one
// map for every scale, each the parent of the one below, and returns the one of scale. Their
// IDs are rolled with rnd.
func (st *Store) Create(rnd *rand.Rand, dim mcdb.Dimension, pos cube.Pos, scale uint8) *Map {
	return st.CreateScales(rnd, dim, pos)[min(scale, MaxScale)]
}

// CreateScales is create, returning the map of every scale.
func (st *Store) CreateScales(rnd *rand.Rand, dim mcdb.Dimension, pos cube.Pos) (all [MaxScale + 1]*Map) {
	parent := int64(-1)
	for sc := int(MaxScale); sc >= 0; sc-- {
		d := New(st.NewID(rnd), dim)
		d.parent = parent
		d.setOrigin(uint8(sc), int32(pos[0]), int32(pos[2])) //nolint:gosec // block X and Z fit int32
		st.Add(d)
		parent = d.id
		all[sc] = d
	}
	return all
}

// Creation is the packet that makes the client know a map: its ID and those of its larger
// maps, scale, dimension and centre.
func (st *Store) Creation(d *Map) *packet.ClientBoundMapItemData {
	pk := d.basePacket()
	ids := []int64{d.id}
	for at := d; at.scale < MaxScale; {
		next := st.ByID(at.parent)
		if next == nil {
			break
		}
		ids = append(ids, next.id)
		at = next
	}
	pk.MapsIncludedIn = protocol.Option(ids)
	return pk
}
