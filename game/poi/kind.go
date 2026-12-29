// Package poi is the world's points of interest as BDS 1.26.70 keeps them: the place of every
// block of a type from the game's own list (beds, job sites, bells, hives, lodestones, lightning
// rods), by dimension, saved with the world and searched by /locate poi. What villagers claim is
// package village's: BDS keeps the claims with each village, and villages do not read this list.
//
// API: advanced (the types follow Minecraft versions).
package poi

import (
	"slices"
	"strings"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/identifier"
)

// Kind is a type of point: its row in Types, which is also its ID in the worlds Helix saves.
type Kind uint16

// None is no type: a block that is no point.
const None Kind = 0xffff

// Types are the types of points of interest. Read-only once the server runs; add to it at boot.
type Types struct {
	_ struct{} `image:"-"` // the same for good: never part of a world's image (debug/playback)

	// rows are the types by Kind.
	rows []data.POIBlock
	// byBlock is the type of each block that has one, by its full name.
	byBlock map[string]Kind
}

// Vanilla is the game's own types, empty when its data cannot be read.
func Vanilla() (*Types, error) {
	t := &Types{byBlock: map[string]Kind{}}
	rows, err := data.ReadPOIBlocks()
	for _, row := range rows {
		t.Add(row)
	}
	return t, err
}

// Add adds a type, or puts row in the place of the one with its name. A block of row that was
// another type's becomes row's.
func (t *Types) Add(row data.POIBlock) Kind {
	row.Name = identifier.Full(row.Name)
	k, ok := t.ByName(row.Name)
	if ok {
		t.rows[k] = row
		for b, of := range t.byBlock {
			if of == k {
				delete(t.byBlock, b)
			}
		}
	} else {
		k = Kind(len(t.rows)) //nolint:gosec // far fewer types than IDs
		t.rows = append(t.rows, row)
	}
	for _, b := range row.Blocks {
		t.byBlock[identifier.Full(b)] = k
	}
	return k
}

// Len is how many types there are: the kinds are 0 to Len-1.
func (t *Types) Len() int { return len(t.rows) }

// Row is what the game says about a kind, false for None or a kind there is not.
func (t *Types) Row(k Kind) (data.POIBlock, bool) {
	if int(k) >= len(t.rows) {
		return data.POIBlock{}, false
	}
	return t.rows[k], true
}

// ByName is the type with the full name, such as minecraft:home.
func (t *Types) ByName(name string) (Kind, bool) {
	i := slices.IndexFunc(t.rows, func(r data.POIBlock) bool { return r.Name == name })
	return Kind(i), i >= 0 //nolint:gosec // a row's index
}

// Tagged are the types in the group with the full name, such as minecraft:village; none for a
// group there is not. A # before the name is taken off.
func (t *Types) Tagged(tag string) []Kind {
	tag = strings.TrimPrefix(tag, identifier.TagPrefix)
	var out []Kind
	for i, r := range t.rows {
		if slices.Contains(r.Tags, tag) {
			out = append(out, Kind(i)) //nolint:gosec // a row's index
		}
	}
	return out
}

// Blocks is what ByState reads of the block registry.
type Blocks interface {
	// Count is how many block states there are: their IDs are 0 to Count-1.
	Count() int
	// Name is the full name of the block a state is of.
	Name(id uint32) string
}

// ByState is the kind of every block state of the registry, by its ID.
func (t *Types) ByState(blocks Blocks) []Kind {
	kinds := make([]Kind, blocks.Count())
	for id := range kinds {
		k, ok := t.byBlock[blocks.Name(uint32(id))] //nolint:gosec // state IDs fit
		if !ok {
			k = None
		}
		kinds[id] = k
	}
	return kinds
}
