package crafting

import (
	"cmp"
	"slices"

	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Unlocks says which of a table's recipes the recipe book hides until a player unlocks them,
// and by what. As with BDS, an item unlocks the recipes that name it and those that make it; a
// recipe that names nothing can never be unlocked and is not in it. Several recipes with one ID
// unlock as one. It does not change after it is built.
type Unlocks struct {
	// ids are the recipes' IDs, in the order of their network IDs.
	ids []string
	// index is each ID's place in ids.
	index map[string]int32
	// byName and byTag are the recipes an item unlocks, by its name and by its tags.
	byName map[string][]unlockItem
	byTag  map[string][]int32
	// byOutput are the recipes that make an item.
	byOutput map[outputItem][]int32
	// always, inWater and manyItems are the recipes unlocked from the start, by being in water
	// and by carrying many items.
	always, inWater, manyItems []int32
	// all are every recipe in ids.
	all []int32
}

// unlockItem is a recipe that an item of one name unlocks.
type unlockItem struct {
	// meta is the item's data value, or anyMeta.
	meta int32
	// recipe is its place in Unlocks.ids.
	recipe int32
}

// outputItem is an item a recipe makes, by network ID and data value.
type outputItem struct {
	id   int32
	meta uint32
}

// ManyItemSlots is how many filled inventory slots unlock what many items unlock, matching BDS.
const ManyItemSlots = 10

// unlockSource is what Unlocks reads of a recipe.
type unlockSource struct {
	id     string
	netID  uint32
	unlock protocol.RecipeUnlockRequirement
	output []protocol.ItemStack
}

// newUnlocks reads the unlocking of a packet's shaped and shapeless recipes, the only kinds that
// have any.
func newUnlocks(pk *packet.CraftingData) *Unlocks {
	list := make([]unlockSource, 0, len(pk.ShapedRecipes)+len(pk.ShapelessRecipes))
	add := func(id string, netID uint32, unlock protocol.Optional[protocol.RecipeUnlockRequirement], output []protocol.ItemStack) {
		need, ok := unlock.Value()
		if ok && (need.Context != protocol.RecipeUnlockContextNone || len(need.Ingredients) > 0) {
			list = append(list, unlockSource{id: id, netID: netID, unlock: need, output: output})
		}
	}
	for i := range pk.ShapedRecipes {
		r := &pk.ShapedRecipes[i]
		add(r.RecipeID, r.RecipeNetworkID, r.UnlockRequirement, r.Output)
	}
	for i := range pk.ShapelessRecipes {
		r := &pk.ShapelessRecipes[i]
		add(r.RecipeID, r.RecipeNetworkID, r.UnlockRequirement, r.Output)
	}
	for i := range pk.UserDataShapelessRecipes {
		r := &pk.UserDataShapelessRecipes[i]
		add(r.RecipeID, r.RecipeNetworkID, r.UnlockRequirement, r.Output)
	}
	slices.SortStableFunc(list, func(a, b unlockSource) int { return cmp.Compare(a.netID, b.netID) })
	u := &Unlocks{index: make(map[string]int32, len(list)), byName: map[string][]unlockItem{}, byTag: map[string][]int32{}, byOutput: map[outputItem][]int32{}}
	for i := range list {
		u.add(&list[i])
	}
	return u
}

// add files one recipe.
func (u *Unlocks) add(r *unlockSource) {
	i, seen := u.index[r.id]
	if !seen {
		i = int32(len(u.ids)) //nolint:gosec // recipes are few
		u.ids, u.index[r.id], u.all = append(u.ids, r.id), i, append(u.all, i)
	}
	switch r.unlock.Context {
	case protocol.RecipeUnlockContextAlwaysUnlocked:
		u.always = append(u.always, i)
	case protocol.RecipeUnlockContextPlayerInWater:
		u.inWater = append(u.inWater, i)
	case protocol.RecipeUnlockContextPlayerHasManyItems:
		u.manyItems = append(u.manyItems, i)
	}
	for _, in := range ingredients(r.unlock.Ingredients) {
		switch {
		case in.Tag != "":
			u.byTag[in.Tag] = append(u.byTag[in.Tag], i)
		case in.Name != "":
			u.byName[in.Name] = append(u.byName[in.Name], unlockItem{meta: in.Meta, recipe: i})
		}
	}
	for _, o := range r.output {
		k := outputItem{id: o.NetworkID, meta: o.MetadataValue}
		u.byOutput[k] = append(u.byOutput[k], i)
	}
}

// ID is the ID of a recipe the other methods gave.
func (u *Unlocks) ID(recipe int32) string { return u.ids[recipe] }

// IDs are the recipes that can be unlocked, in the order of their network IDs. Do not change it.
func (u *Unlocks) IDs() []string { return u.ids }

// Can reports whether a recipe can be unlocked.
func (u *Unlocks) Can(id string) bool { _, ok := u.index[id]; return ok }

// Always are the recipes every player has. Do not change it.
func (u *Unlocks) Always() []int32 { return u.always }

// InWater are the recipes being in water unlocks. Do not change it.
func (u *Unlocks) InWater() []int32 { return u.inWater }

// ManyItems are the recipes ManyItemSlots filled slots unlock. Do not change it.
func (u *Unlocks) ManyItems() []int32 { return u.manyItems }

// All are all recipes that can be unlocked. Do not change it.
func (u *Unlocks) All() []int32 { return u.all }

// AppendByItem appends the recipes an item with network ID netID unlocks, in no order and maybe
// more than once.
func (u *Unlocks) AppendByItem(dst []int32, it Item, netID int32) []int32 {
	if it.Empty() {
		return dst
	}
	for _, e := range u.byName[it.Name] {
		if e.meta == anyMeta || e.meta == int32(it.Meta) {
			dst = append(dst, e.recipe)
		}
	}
	for _, tag := range it.Tags {
		dst = append(dst, u.byTag[tag]...)
	}
	return append(dst, u.byOutput[outputItem{id: netID, meta: uint32(uint16(it.Meta))}]...) //nolint:gosec // data values as the packet writes them
}

// Unlocks says how the table's recipes are unlocked. It is built on first use. Runs: anywhere.
func (t *Table) Unlocks() *Unlocks {
	if u := t.unlocks.Load(); u != nil {
		return u
	}
	u := newUnlocks(t.source)
	t.unlocks.Store(u)
	return u
}
