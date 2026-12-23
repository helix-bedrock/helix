package player

import (
	"sync"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/server/registry"
)

// Items as commands name them: BDS 1.26.70 still takes the names from before blocks were split
// up, and the data value that told them apart, also after the new name: "stone" 1 is granite,
// "white_wool" 1 is orange wool.

// commandItemNames are the old names of the game data, nil when it does not load. Read once.
var commandItemNames = sync.OnceValue(func() *data.CommandItemNames {
	names, err := data.ReadCommandItemNames()
	if err != nil {
		return nil
	}
	return names
})

// itemFamilies are the old names of split items by the name of their first item.
var itemFamilies = sync.OnceValue(func() map[string]string {
	t, names := oldItemTables(), commandItemNames()
	if t == nil || names == nil {
		return nil
	}
	families := make(map[string]string, len(names.Split))
	for _, old := range names.Split {
		first, _ := t.items.Upgrade(old, 0)
		families[first] = old
	}
	return families
})

// CommandItem is NewItem with the item a command names by name and data value. Runs: anywhere.
func (s *Host) CommandItem(name string, count int, data int16) (ItemStack, bool) {
	return s.NewItem(commandItem(name, data, count))
}

// The old names of the leaves, the leaves of the acacia and the dark oak, and the saplings.
const (
	oldLeaves  = identifier.Prefix + "leaves"
	oldLeaves2 = identifier.Prefix + "leaves2"
	oldSapling = identifier.Prefix + "sapling"
)

// kindBits are the bits of the data value that say which kind a leaves or sapling item is. Those
// above are how leaves decay and a sapling's age.
var kindBits = map[string]int16{
	oldLeaves: 3, oldLeaves2: 3, oldSapling: 7,
}

// commandItem is the item and aux value a command means by a name and data value, in the order
// NewItem takes them.
func commandItem(name string, data int16, count int) (item string, n int, aux int16) {
	t, names := oldItemTables(), commandItemNames()
	full := identifier.Full(name)
	if t == nil || names == nil || !identifier.Vanilla(full) {
		return name, count, data
	}
	if family, ok := itemFamilies()[full]; ok {
		full = family
	}
	if odd, ok := names.OddData[full][data]; ok {
		return odd, count, 0
	}
	if mask, ok := kindBits[full]; ok {
		data &= mask
	}
	item, aux = t.items.Upgrade(full, data)
	// A value no item had is the first item.
	if first, zero := t.items.Upgrade(full, 0); item != first && aux == data && data != 0 {
		return first, count, zero
	}
	return item, count, aux
}

// commandItemList is the item names clients are offered, as BDS's Item list has them: every item,
// then the old names commands still take.
func (h *Host) commandItemList() []string {
	var items []string
	// Block-only entries (MaxStack 0: double slabs, wall signs...) are not items, and
	// BDS's Item list leaves them out.
	h.reg.Items.Each(func(t registry.ItemType) {
		if t.MaxStack > 0 {
			items = appendCommandNames(items, t.Name)
		}
	})
	items = appendCommandNames(items, blockname.Air) // no item, but /replaceitem empties a slot with it
	if old := commandItemNames(); old != nil {
		for _, name := range old.Listed {
			items = appendCommandNames(items, name)
		}
		for _, name := range old.ListedShort {
			items = append(items, identifier.Short(name))
		}
	}
	return items
}

// ItemShownName is the name shown for an item nobody has renamed. Potions are all shown as
// their water bottle. Runs: anywhere.
func ItemShownName(s ItemStack) string { return registry.ShownItemName(s.Name, s.Meta) }
