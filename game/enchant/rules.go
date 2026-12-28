package enchant

import (
	"maps"
	"slices"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
)

// Rules is what enchanting reads about items and blocks.
type Rules struct {
	// items are each item's enchant slot and value.
	items map[string]data.EnchantItem
	// repair are the materials that mend an item on an anvil.
	repair map[string][]string
	// transmit are the blocks bookshelf power passes through.
	transmit map[string]bool
	// words are what a table's option names are made of.
	words []string
	// repairable are the items with BDS's repairable component, which work out repairs through
	// their own rules.
	repairable map[string]*item.RepairRules

	// Bookshelf is the block that powers a table.
	Bookshelf string
	// Material is what a table's lapis slot takes; "" takes anything.
	Material string
}

// NewRules is rules without an item or a block.
func NewRules() *Rules {
	return &Rules{items: map[string]data.EnchantItem{}, repair: map[string][]string{}, transmit: map[string]bool{}, repairable: map[string]*item.RepairRules{}}
}

// LoadRules is BDS's rules, from helix-data's enchanting table.
func LoadRules(d *data.Enchanting) (*Rules, error) {
	repairable, err := item.LoadRepairRules()
	if err != nil {
		return nil, err
	}
	r := &Rules{
		items: d.Items, repair: d.Repair, transmit: make(map[string]bool, len(d.Transmit)), words: d.OptionWords,
		repairable: repairable, Bookshelf: d.Bookshelf, Material: itemname.LapisLazuli,
	}
	for _, block := range d.Transmit {
		r.transmit[block] = true
	}
	return r, nil
}

// Clone is a copy that can be changed without touching what others read.
func (r *Rules) Clone() *Rules {
	c := *r
	c.items, c.repair, c.transmit = maps.Clone(r.items), maps.Clone(r.repair), maps.Clone(r.transmit)
	return &c
}

// Item is what an item takes enchantments on and how well, zero for one that takes none.
func (r *Rules) Item(name string) data.EnchantItem { return r.items[name] }

// SetItem sets which enchantments an item takes (a bit set of slots) and how well (a table's power
// rises with value). Zero for both takes it off tables.
func (r *Rules) SetItem(name string, slot uint32, value int32) {
	if slot == 0 && value == 0 {
		delete(r.items, name)
		return
	}
	r.items[name] = data.EnchantItem{Slot: slot, Value: value}
}

// RepairedBy reports whether material mends the item called name on an anvil.
func (r *Rules) RepairedBy(name, material string) bool {
	return slices.Contains(r.repair[name], material)
}

// SetRepair sets what mends an item on an anvil; no materials is nothing.
func (r *Rules) SetRepair(name string, materials []string) {
	if len(materials) == 0 {
		delete(r.repair, name)
		return
	}
	r.repair[name] = slices.Clone(materials)
}

// Repairable is the repairable component of an item, false without one.
func (r *Rules) Repairable(name string) (*item.RepairRules, bool) {
	rules, ok := r.repairable[name]
	return rules, ok
}

// SetPath sets whether bookshelf power passes through a block on its way to a table.
func (r *Rules) SetPath(block string, passes bool) {
	if passes {
		r.transmit[block] = true
	} else {
		delete(r.transmit, block)
	}
}

// Shelves is BDS's count of the bookshelves around a table: each of the 8 spots around it must be
// clear on both levels, and then the shelves behind it count on both levels, with the two beside the
// corner for a corner spot. name is the block at an offset from the table, "" where none is loaded.
func (r *Rules) Shelves(name func(x, y, z int) string) int32 {
	var n int32
	count := func(x, z int) {
		for y := range 2 {
			if name(x, y, z) == r.Bookshelf {
				n++
			}
		}
	}
	for dz := -1; dz <= 1; dz++ {
		for dx := -1; dx <= 1; dx++ {
			if dx == 0 && dz == 0 || !r.transmit[name(dx, 0, dz)] || !r.transmit[name(dx, 1, dz)] {
				continue
			}
			count(2*dx, 2*dz)
			if dx != 0 && dz != 0 {
				count(2*dx, dz)
				count(dx, 2*dz)
			}
		}
	}
	return n
}
