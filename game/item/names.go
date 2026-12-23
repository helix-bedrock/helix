// Package item is what is true of an item by its name alone, without a stack of it: the name
// clients show for it (and, from the same list, for entities). Item stacks are player.ItemStack.
//
// API: advanced (the tables follow Minecraft versions).
package item

import (
	"maps"
	"sync"
	"sync/atomic"

	"github.com/helix-bedrock/helix-data/data"
)

// shownNames are the names BDS puts into the answers of its commands, read from the data on
// first use. Data that does not load leaves the rule most names follow; its own test loads it.
var shownNames = sync.OnceValue(func() data.ShownNames {
	names, err := data.AllShownNames()
	if err != nil {
		return data.ShownNames{}
	}
	return names
})

// shownCache keeps the names worked out so far. The map in it is never changed, only swapped,
// so reading it costs nothing.
type shownCache struct {
	// names are the shown names by identifier.
	names atomic.Pointer[map[string]string]
}

// get is the shown name of id, worked out by of the first time.
func (c *shownCache) get(id string, of func(names data.ShownNames, id string) string) string {
	old := c.names.Load()
	if old != nil {
		if name, ok := (*old)[id]; ok {
			return name
		}
	}
	next := map[string]string{}
	if old != nil {
		next = maps.Clone(*old)
	}
	name := of(shownNames(), id)
	next[id] = name
	// Another region may have added one in between; then this one is worked out again later.
	c.names.CompareAndSwap(old, &next)
	return name
}

// The names worked out so far.
var shownEntityCache, shownItemCache shownCache

// ShownEntityName is the name shown for an entity type without a name tag. Runs: anywhere.
func ShownEntityName(typ string) string {
	return shownEntityCache.get(typ, data.ShownNames.Entity)
}

// ShownName is the name shown for an item nobody has renamed, by its name and aux value. Potions
// are all shown as their water bottle. Runs: anywhere.
func ShownName(name string, aux int16) string {
	if shown, ok := shownNames().ItemByAux(name, aux); ok {
		return shown
	}
	return shownItemCache.get(name, data.ShownNames.Item)
}
