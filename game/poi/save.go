package poi

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/helix-bedrock/world/dbkey"
	"github.com/helix-bedrock/world/mcdb"
)

// The world keeps the points in level keys, as BDS 1.26.70 does (package mcdb has the format):
// the types with the IDs this world uses for them, and per dimension a list of its regions and
// the points of each.

// Store is where points are saved: a world's level keys. mcdb.WorldStore is one.
type Store interface {
	// LoadLevel reads a key, mcdb.ErrNotFound for one there is not.
	LoadLevel(key string) ([]byte, error)
	// StoreLevel writes a key.
	StoreLevel(key string, value []byte) error
}

// Load reads the dimension's points from a store; a world that has none yet leaves the index
// empty. Points of types this server does not know are left out. A region that cannot be read is
// left out too, and its error returned with the rest loaded: its chunks bring the points back as
// they load. Runs: before the dimension ticks.
func (x *Index) Load(store Store, dim mcdb.Dimension) error {
	kinds, same, err := x.loadTypes(store)
	if err != nil {
		return err
	}
	b, err := store.LoadLevel(mcdb.LevelKeyPOIRegions(dim))
	if errors.Is(err, mcdb.ErrNotFound) {
		return nil
	} else if err != nil {
		return fmt.Errorf("points of interest: %w", err)
	}
	refs, err := mcdb.DecodePOIRegionIndex(b)
	if err != nil {
		return fmt.Errorf("points of interest: %w", err)
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.listDirty = !same
	var bad []error
	for _, ref := range refs {
		b, err := store.LoadLevel(ref.Key)
		var points []mcdb.POI
		if err == nil {
			points, err = mcdb.DecodePOIRegion(b)
		}
		if err != nil {
			bad = append(bad, fmt.Errorf("points of interest %s: %w", ref.Key, err))
			continue
		}
		// Other IDs in the world than this server's: the region is saved again with these.
		r := &region{dirty: !same}
		for _, p := range points {
			if k, ok := kinds[p.Type]; ok {
				p.Type = uint16(k)
				r.points = append(r.points, p)
			}
		}
		x.regions[regionPos{ref.X, ref.Z}] = r
	}
	return errors.Join(bad...)
}

// loadTypes reads the world's table of types: the kind of each ID it uses, and whether the table
// is the one Save writes.
func (x *Index) loadTypes(store Store) (kinds map[uint16]Kind, same bool, err error) {
	b, err := store.LoadLevel(dbkey.POITypes)
	if errors.Is(err, mcdb.ErrNotFound) {
		return nil, false, nil
	} else if err != nil {
		return nil, false, fmt.Errorf("types of points of interest: %w", err)
	}
	saved, err := mcdb.DecodePOITypes(b)
	if err != nil {
		return nil, false, err
	}
	kinds = make(map[uint16]Kind, len(saved))
	for _, t := range saved {
		if k, ok := x.types.ByName(t.Name); ok {
			kinds[t.ID] = k
		}
	}
	return kinds, slices.Equal(saved, x.types.saved()), nil
}

// saved is the table of types as a world keeps it.
func (t *Types) saved() []mcdb.POIType {
	out := make([]mcdb.POIType, len(t.rows))
	for i, r := range t.rows {
		out[i] = mcdb.POIType{ID: uint16(i), Name: r.Name} //nolint:gosec // far fewer types than IDs
	}
	return out
}

// Save writes what changed since the last save. A write that fails is tried again by the next
// one. Runs: anywhere; it holds the lock only while it encodes.
func (x *Index) Save(store Store, dim mcdb.Dimension) error {
	type write struct {
		// key and value are the level key and what goes there.
		key   string
		value []byte
		// again marks it for the next save.
		again func()
	}
	var writes []write
	x.mu.Lock()
	all := slices.SortedFunc(maps.Keys(x.regions), func(a, b regionPos) int {
		return cmp.Or(cmp.Compare(a.X, b.X), cmp.Compare(a.Z, b.Z))
	})
	refs := make([]mcdb.POIRegionRef, 0, len(all))
	for _, p := range all {
		r, key := x.regions[p], mcdb.LevelKeyPOIRegion(dim, p.X, p.Z)
		refs = append(refs, mcdb.POIRegionRef{Key: key, X: p.X, Z: p.Z})
		if r.dirty {
			r.dirty = false
			writes = append(writes, write{key, mcdb.AppendPOIRegion(nil, r.points), func() { r.dirty = true }})
		}
	}
	// The regions go first, so the list never names one that is not there.
	if x.listDirty {
		x.listDirty = false
		again := func() { x.listDirty = true }
		writes = append(writes, write{dbkey.POITypes, mcdb.AppendPOITypes(nil, x.types.saved()), again})
		if len(refs) != 0 {
			writes = append(writes, write{mcdb.LevelKeyPOIRegions(dim), mcdb.AppendPOIRegionIndex(nil, refs), again})
		}
	}
	x.mu.Unlock()
	var bad []error
	for _, w := range writes {
		if err := store.StoreLevel(w.key, w.value); err != nil {
			bad = append(bad, fmt.Errorf("save points of interest %s: %w", w.key, err))
			x.mu.Lock()
			w.again()
			x.mu.Unlock()
		}
	}
	return errors.Join(bad...)
}

// Unsaved marks every region as changed again, for a caller that put the points back to what they were earlier: the store
// has them as they were later.
func (x *Index) Unsaved() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.listDirty = true
	for _, r := range x.regions {
		r.dirty = true
	}
}
