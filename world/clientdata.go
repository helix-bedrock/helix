package world

import (
	"maps"
	"slices"

	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/world/hx"
	"github.com/helix-bedrock/world/nbtkey"
)

// A client gets of a block entity only what it draws or shows: never what a block holds,
// the loot table and seed it will be filled from, or what the server alone works with. That
// is Helix's own rule, beyond BDS, which sends the whole saved compound with a chunk.
// Everything a client gets of a block entity, live or stored, passes clientData or
// rawNetworkData.

// blockEntityVersion is the field BDS 1.26.70 puts in every block entity it saves.
const blockEntityVersion = "BlockEntityVersion"

// Fields of single block entity types the rules below name.
const (
	// movingEntityTag is the block entity a piston carries, whole, in its moving block's.
	movingEntityTag = "movingEntity"
	// occupantsTag is a hive's bees, each as its saved entity.
	occupantsTag = "Occupants"
	// shownItemTag is the one item of a decorated pot and of a suspicious block.
	shownItemTag = "item"
	// brushCountTag is how far a suspicious block is brushed.
	brushCountTag = "brush_count"
)

// hiddenAlways are the fields hidden in every type and at every depth, so also inside an
// item a block shows: what it holds, the loot it will be filled from and a book's pages.
var hiddenAlways = [...]string{
	nbtkey.Items, nbtkey.StorageContent, nbtkey.Findable, nbtkey.LootTable, nbtkey.LootTableSeed, nbtkey.Pages,
	hx.ItemsRefTag, hx.PagesRefTag, hx.LightMarker,
}

// clientRule is what one block entity type hides or shows beside hiddenAlways.
type clientRule struct {
	// only lists the fields the client gets; every field is sent when it is empty. A type
	// whose saved compound is mostly the server's own is listed this way.
	only []string
	// hide are fields hidden in this type.
	hide []string
	// trimmed is a compound field sent with the fields trimTo only.
	trimmed string
	trimTo  []string
	// items is set for a type whose own Items list the client draws, pages for one whose
	// book it reads.
	items, pages bool
}

// clientRules are the rules by block entity ID; one not listed hides hiddenAlways only.
var clientRules = map[string]clientRule{
	nbtkey.BlockEntityShelf:             {items: true},
	nbtkey.BlockEntityChiseledBookshelf: {items: true},
	nbtkey.BlockEntityLectern:           {pages: true},
	nbtkey.BlockEntityBeehive:           {hide: []string{occupantsTag}},
	// A pot's item is seen nowhere: the block draws its sherds and its wobble.
	nbtkey.BlockEntityDecoratedPot: {hide: []string{shownItemTag}},
	nbtkey.BlockEntityVault: {only: []string{
		"display_item", "connected_players", "connected_particle_range",
	}},
	nbtkey.BlockEntityTrialSpawner: {
		// The current mob, drawn spinning; what it will wear comes from a loot table.
		only: []string{"spawn_data"}, trimmed: "spawn_data", trimTo: []string{"TypeId", "Weight"},
	},
}

// commonFields go with every type, whatever its rule lists.
var commonFields = [...]string{nbtkey.ID, nbtkey.X, nbtkey.Y, nbtkey.Z, nbtkey.IsMovable, nbtkey.CustomName, blockEntityVersion}

// clientData is the client's view of a block entity's compound. m is never changed: it is
// returned as it is when it hides nothing, else copied as far as something is left out.
func clientData(m map[string]any) map[string]any {
	id, _ := m[nbtkey.ID].(string)
	rule := clientRules[id]
	out, copied := m, false
	own := func() map[string]any {
		if !copied {
			out, copied = maps.Clone(m), true
		}
		return out
	}
	for k, v := range m {
		switch {
		case k == nbtkey.Items && rule.items:
			if shown, changed := withoutHidden(v, false); changed {
				own()[k] = shown
			}
		case slices.Contains(hiddenAlways[:], k), slices.Contains(rule.hide, k),
			rule.only != nil && !slices.Contains(rule.only, k) && !slices.Contains(commonFields[:], k),
			// The item of a suspicious block shows once brushing has begun, and hides again
			// when the sand has settled.
			k == shownItemTag && id == nbtkey.BlockEntityBrushableBlock && !brushed(m):
			delete(own(), k)
		case k == rule.trimmed:
			own()[k] = trimmed(v, rule.trimTo)
		case k == movingEntityTag:
			if carried, ok := v.(map[string]any); ok {
				own()[k] = clientData(carried)
			}
		default:
			if shown, changed := withoutHidden(v, rule.pages); changed {
				own()[k] = shown
			}
		}
	}
	return out
}

// trimmed is the compound v with the fields keep only.
func trimmed(v any, keep []string) map[string]any {
	m, _ := v.(map[string]any)
	out := make(map[string]any, len(keep))
	for _, k := range keep {
		if f, ok := m[k]; ok {
			out[k] = f
		}
	}
	return out
}

// brushed reports whether a suspicious block's compound is one being brushed.
func brushed(m map[string]any) bool {
	n, _ := m[brushCountTag].(int32)
	return n > 0
}

// withoutHidden is v without hiddenAlways at any depth, and whether that changed it; what
// did not change is shared. pages keeps book pages.
func withoutHidden(v any, pages bool) (any, bool) {
	switch v := v.(type) {
	case map[string]any:
		var out map[string]any
		for k, e := range v {
			hidden := (!pages || k != nbtkey.Pages) && slices.Contains(hiddenAlways[:], k)
			if !hidden {
				shown, changed := withoutHidden(e, pages)
				if !changed {
					continue
				}
				e = shown
			}
			if out == nil {
				out = maps.Clone(v)
			}
			if hidden {
				delete(out, k)
			} else {
				out[k] = e
			}
		}
		if out != nil {
			return out, true
		}
	case []any:
		var out []any
		for i, e := range v {
			if shown, changed := withoutHidden(e, pages); changed {
				if out == nil {
					out = slices.Clone(v)
				}
				out[i] = shown
			}
		}
		if out != nil {
			return out, true
		}
	}
	return v, false
}

// SavedNetworkData is the client's view of a saved compound: it without what the client
// never needs.
func SavedNetworkData(saved map[string]any) map[string]any { return clientData(saved) }

// rawNetworkData is the client's view of a stored compound, decoding none of a big field it
// leaves out.
func rawNetworkData(raw []byte) map[string]any {
	m, err := nbt.DecodeWithout(raw, nbt.LittleEndian, networkHiddenTag)
	if err != nil {
		return map[string]any{}
	}
	if showsHidden(m) {
		// Shelves and lecterns are small: they are read again, whole.
		if m, err = nbt.DecodeWithout(raw, nbt.LittleEndian, nil); err != nil {
			return map[string]any{}
		}
	}
	return clientData(m)
}

// showsHidden reports whether the client needs a field of m's type that networkHiddenTag
// leaves out.
func showsHidden(m map[string]any) bool {
	id, _ := m[nbtkey.ID].(string)
	rule := clientRules[id]
	return rule.items || rule.pages
}

// networkHiddenTag reports a saved field hidden in nearly every type, so a store need not
// read it. The lists named are skipped whole, so nothing inside them is asked about.
func networkHiddenTag(name string) bool { return slices.Contains(hiddenAlways[:], name) }
