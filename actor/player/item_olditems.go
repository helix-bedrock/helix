package player

import (
	"strconv"
	"strings"
	"sync"

	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/itemupgrader"
	"github.com/helix-bedrock/world/nbtkey"
)

// Keys only items of old versions are saved with.
const (
	// oldItemID is what an item was called by before it had a Name: a number before 1.6.
	oldItemID = "id"
	// oldEggIdentifier is the mob of a spawn egg from when all eggs were one item.
	oldEggIdentifier = "ItemIdentifier"
)

// oldSpawnEgg is the item all spawn eggs were, and spawnEggTail what ends the name of the
// item each has been since.
const (
	oldSpawnEgg  = "minecraft:spawn_egg"
	spawnEggTail = "_spawn_egg"
)

// oldItems is what items saved by older versions are brought up to date with.
type oldItems struct {
	// items has the names, blocks the block states.
	items  *itemupgrader.Upgrader
	blocks *chunk.Upgrader
}

// oldItemTables loads the tables of old items, once. They are nil if they would not load,
// which leaves old items as they were saved.
var oldItemTables = sync.OnceValue(func() *oldItems {
	items, err := itemupgrader.New()
	if err != nil {
		return nil
	}
	blocks, err := chunk.NewUpgrader()
	if err != nil {
		return nil
	}
	return &oldItems{items: items, blocks: blocks}
})

// namedItem is the current item and aux value of a name in the game's data, which may be one of long ago,
// leave out the namespace and end in an aux value: "bucket:2" is a bucket of cod.
func namedItem(s string) (string, int16) {
	var aux int16
	if i := strings.LastIndexByte(s, ':'); i >= 0 {
		if n, err := strconv.ParseInt(s[i+1:], 10, 16); err == nil {
			s, aux = s[:i], int16(n)
		}
	}
	return upgradedItem(identifier.Full(s), aux)
}

// upgradedItem is the current item and aux value of an item's full name, which may be an old
// one, and its aux value.
func upgradedItem(name string, aux int16) (string, int16) {
	if t := oldItemTables(); t != nil {
		return t.items.Upgrade(name, aux)
	}
	return name, aux
}

// savedItemName is the name in a saved item, or the name its number stood for.
func savedItemName(m map[string]any) string {
	if name, _ := m[nbtkey.Name].(string); name != "" {
		return name
	}
	switch id := m[oldItemID].(type) {
	case string:
		return id
	case int16:
		if t := oldItemTables(); t != nil {
			name, _ := t.items.NumericName(id)
			return name
		}
	}
	return ""
}

// upgrade gives an item just read, saved as m, the name, aux value and block it has in this
// version, as BDS does on load. An item saved by this version stays as it is.
func (s *ItemStack) upgrade(m map[string]any) {
	t := oldItemTables()
	if t == nil {
		return
	}
	saved, aux := s.Name, s.Meta
	// An egg that names its mob is that mob's, whatever its aux value.
	if mob, _ := m[oldEggIdentifier].(string); mob != "" && saved == oldSpawnEgg {
		s.Name, s.Meta = mob+spawnEggTail, 0
		return
	}
	s.Name, s.Meta = t.items.Upgrade(saved, aux)
	if s.Block != nil {
		if b, err := t.blocks.UpgradeState(s.Block); err == nil {
			s.Block = b
		}
		// The block says better than the aux value which of the items it became is meant.
		if name, _ := s.Block[nbtkey.BlockName].(string); name != s.Name && t.items.Split(saved, name) {
			s.Name, s.Meta = name, 0
		}
		return
	}
	// Up to 1.8 a block item was saved without its block, which its aux value told.
	if name, ok := t.items.Block(saved); ok {
		if b, err := t.blocks.LegacyState(name, aux); err == nil {
			s.Block, s.Meta = b, 0
		}
	}
}

// itemBlock is the block of a block item that is saved without one and has aux value 0,
// or nil for an item that places none.
func itemBlock(item string) map[string]any {
	t := oldItemTables()
	if t == nil {
		return nil
	}
	name, ok := t.items.Block(item)
	if !ok {
		return nil
	}
	b, err := t.blocks.LegacyState(name, 0)
	if err != nil {
		return nil
	}
	return b
}
