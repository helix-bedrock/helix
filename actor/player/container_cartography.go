package player

import (
	"math/rand/v2"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/game/crafting"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// The cartography table and BDS 1.26.60's map recipes: MapExtendingRecipe (assemble,
// matches), MapCloningRecipe, MapLockingRecipe and
// MapUpgradingRecipe, each with a crafting table and a cartography table UUID (locking only at
// the cartography table). The research note is private.
const (
	cartographyRecipes = "cartography_table"
	// The table's slots of the UI container: the map and what is added to it.
	cartographyInputSlot      = 12
	cartographyAdditionalSlot = 13

	// mapExtendPaper is the paper a crafting table's map extending takes, around the map in
	// the middle slot.
	mapExtendPaper   = 8
	mapExtendMiddle  = 4
	mapLockedIDRange = 1 << 32
)

// The map recipes' UUIDs.
var (
	mapExtendRecipe       = uuid.UUID{0xd3, 0x92, 0xb0, 0x75, 0x4b, 0xa1, 0x40, 0xae, 0x87, 0x89, 0xaf, 0x86, 0x8d, 0x56, 0xf6, 0xce} // d392b075-4ba1-40ae-8789-af868d56f6ce
	mapExtendCartography  = uuid.UUID{0x8b, 0x36, 0x26, 0x8c, 0x18, 0x29, 0x48, 0x3c, 0xa0, 0xf1, 0x99, 0x3b, 0x71, 0x56, 0xa8, 0xf2} // 8b36268c-1829-483c-a0f1-993b7156a8f2
	mapCloneRecipe        = uuid.UUID{0x85, 0x93, 0x97, 0x55, 0xba, 0x10, 0x4d, 0x9d, 0xa4, 0xcc, 0xef, 0xb7, 0xa8, 0xe9, 0x43, 0xc4} // 85939755-ba10-4d9d-a4cc-efb7a8e943c4
	mapCloneCartography   = uuid.UUID{0x44, 0x2d, 0x85, 0xed, 0x82, 0x72, 0x45, 0x43, 0xa6, 0xf1, 0x41, 0x8f, 0x90, 0xde, 0xd0, 0x5d} // 442d85ed-8272-4543-a6f1-418f90ded05d
	mapUpgradeRecipe      = uuid.UUID{0xae, 0xcd, 0x22, 0x94, 0x4b, 0x94, 0x43, 0x4b, 0x86, 0x67, 0x44, 0x99, 0xbb, 0x2c, 0x93, 0x27} // aecd2294-4b94-434b-8667-4499bb2c9327
	mapUpgradeCartography = uuid.UUID{0x98, 0xc8, 0x4b, 0x38, 0x10, 0x85, 0x46, 0xbd, 0xb1, 0xce, 0xdd, 0x38, 0xc1, 0x59, 0xe6, 0xcc} // 98c84b38-1085-46bd-b1ce-dd38c159e6cc
	mapLockCartography    = uuid.UUID{0x60, 0x22, 0x34, 0xe4, 0xca, 0xc1, 0x43, 0x53, 0x8b, 0xb7, 0xb1, 0xeb, 0xff, 0x70, 0x02, 0x4b} // 602234e4-cac1-4353-8bb7-b1ebff70024b
)

// cartographyTakes reports whether a cartography table's two slots take the item: maps, paper,
// compasses and glass panes, the same for both, as in BDS.
func cartographyTakes(name string) bool {
	switch name {
	case itemname.FilledMap, itemname.EmptyMap, itemname.Paper, itemname.Compass,
		itemname.LodestoneCompass, itemname.RecoveryCompass, blockname.GlassPane:
		return true
	}
	return false
}

// useCartography is what clicking a cartography table does.
func (p *Player) useCartography(r *world.Region, u *BlockUse) bool {
	p.openStation(r, u, ContainerCartography, byte(protocol.ContainerTypeCartography))
	return true
}

// mapRecipeResult is the result of one of the map recipes from the items it is given, nil
// for a UUID that is none of them. Locking is mapLock: it makes a map.
func (s *Host) mapRecipeResult(recipe uuid.UUID) func([]ItemStack) (ItemStack, uint8) {
	switch recipe {
	case mapExtendRecipe:
		return func(g []ItemStack) (ItemStack, uint8) { return s.mapExtend(g, false) }
	case mapExtendCartography:
		return func(g []ItemStack) (ItemStack, uint8) { return s.mapExtend(g, true) }
	case mapCloneRecipe, mapCloneCartography:
		return s.mapClone
	case mapUpgradeRecipe, mapUpgradeCartography:
		return s.mapUpgrade
	}
	return nil
}

// mapInputs splits a recipe's items into the one filled map and the rest, false unless there
// is exactly one filled map. at is the map's place among the items.
func mapInputs(items []ItemStack) (m ItemStack, at int, rest []ItemStack, ok bool) {
	at = -1
	for i, s := range items {
		switch {
		case s.Empty():
		case s.Name == itemname.FilledMap:
			if at >= 0 {
				return ItemStack{}, -1, nil, false
			}
			m, at = s, i
		default:
			rest = append(rest, s)
		}
	}
	return m, at, rest, at >= 0
}

// onlyOf reports whether every stack is of one item, and how many stacks there are.
func onlyOf(items []ItemStack, name string) (int, bool) {
	for _, s := range items {
		if s.Name != name {
			return 0, false
		}
	}
	return len(items), true
}

// mapResult is a copy of a map item for a recipe's result, one of it.
func mapResult(m ItemStack) ItemStack {
	m.Count = 1
	m.Tag = cloneTag(m.Tag)
	return m
}

// mapExtend is BDS's map extending: one map that is not locked nor an explorer map, under
// the largest scale, with paper (one at the cartography table, eight around it at the crafting
// table) becomes its parent map, centred on it the first time.
func (s *Host) mapExtend(items []ItemStack, cartography bool) (ItemStack, uint8) {
	m, at, rest, ok := mapInputs(items)
	n, paper := onlyOf(rest, itemname.Paper)
	want := mapExtendPaper
	if cartography {
		want = 1
	}
	if !ok || !paper || n < want || (!cartography && at != mapExtendMiddle) || m.Meta > mapMetaLocator {
		return ItemStack{}, protocol.ItemStackResponseStatusMismatchedRecipeForInputGridItems
	}
	d := s.mapByID(mapID(m))
	if d == nil {
		return ItemStack{}, protocol.ItemStackResponseStatusInvalidCraftRequest
	}
	d.mu.Lock()
	locked, scale, parentID, x, z := d.locked, d.scale, d.parent, d.x, d.z
	d.mu.Unlock()
	parent := s.mapByID(parentID)
	if locked || scale >= mapMaxScale || parent == nil {
		return ItemStack{}, protocol.ItemStackResponseStatusInvalidCraftRequest
	}
	if !mapFlag(m, mapTagInit) {
		parent.mu.Lock()
		parent.setOrigin(scale+1, x, z)
		parent.mu.Unlock()
	}
	out := withTag(mapResult(m), mapTagUUID, parent.id)
	return withTag(out, mapTagInit, uint8(1)), protocol.ItemStackResponseStatusOK
}

// mapClone is map cloning: a map and empty maps make that many more of the map.
func (s *Host) mapClone(items []ItemStack) (ItemStack, uint8) {
	m, _, rest, ok := mapInputs(items)
	n, empty := onlyOf(rest, itemname.EmptyMap)
	if !ok || !empty || n == 0 || s.mapByID(mapID(m)) == nil {
		return ItemStack{}, protocol.ItemStackResponseStatusMismatchedRecipeForInputGridItems
	}
	out := mapResult(m)
	out.Count = uint8(n + 1) //nolint:gosec // at most nine slots
	return out, protocol.ItemStackResponseStatusOK
}

// mapUpgrade is map upgrading: a map that is not locked, with a compass, shows players.
func (s *Host) mapUpgrade(items []ItemStack) (ItemStack, uint8) {
	m, _, rest, ok := mapInputs(items)
	n, compass := onlyOf(rest, itemname.Compass)
	if !ok || !compass || n != 1 || mapFlag(m, mapTagPlayers) {
		return ItemStack{}, protocol.ItemStackResponseStatusMismatchedRecipeForInputGridItems
	}
	d := s.mapByID(mapID(m))
	if d == nil {
		return ItemStack{}, protocol.ItemStackResponseStatusInvalidCraftRequest
	}
	d.mu.Lock()
	locked := d.locked
	d.mu.Unlock()
	if locked {
		return ItemStack{}, protocol.ItemStackResponseStatusInvalidCraftRequest
	}
	return withTag(mapResult(m), mapTagPlayers, uint8(1)), protocol.ItemStackResponseStatusOK
}

// mapLock is map locking: a map that is not locked, with a glass pane, becomes a locked copy
// under a new random ID, as BDS's assemble draws one. The copy joins the world's maps once the
// request is accepted.
func (p *Player) mapLock(items []ItemStack) (ItemStack, uint8) {
	s := p.s
	m, _, rest, ok := mapInputs(items)
	n, pane := onlyOf(rest, blockname.GlassPane)
	if !ok || !pane || n != 1 {
		return ItemStack{}, protocol.ItemStackResponseStatusMismatchedRecipeForInputGridItems
	}
	d := s.mapByID(mapID(m))
	if d == nil {
		return ItemStack{}, protocol.ItemStackResponseStatusInvalidCraftRequest
	}
	d.mu.Lock()
	locked := d.locked
	d.mu.Unlock()
	if locked {
		return ItemStack{}, protocol.ItemStackResponseStatusInvalidCraftRequest
	}
	id := rand.Int64N(mapLockedIDRange) //nolint:gosec // an ID, not a secret
	for s.mapByID(id) != nil {
		id = rand.Int64N(mapLockedIDRange) //nolint:gosec // an ID, not a secret
	}
	p.requests.craft.after.lockedMap = lockedClone(d, id)
	out := withTag(mapResult(m), mapTagUUID, id)
	out = withTag(out, mapTagInit, uint8(1))
	out.Meta = mapMetaLocked
	return out, protocol.ItemStackResponseStatusOK
}

// craftCartography is a craft at the cartography table without the name box: as with it,
// with no name, so the result loses any name (BDS reads an empty name the same way).
func (p *Player) craftCartography(a *protocol.CraftRecipeStackRequestAction) (uint8, []slotRef) {
	c := &p.requests.craft
	if c.active || len(c.results) != 0 {
		return protocol.ItemStackResponseStatusRequestAlreadyInProgress, nil
	}
	if a.NumberOfCrafts == 0 {
		return protocol.ItemStackResponseStatusInvalidNumCrafts, nil
	}
	return p.cartographyCraft(a.RecipeNetworkID, a.NumberOfCrafts, ""), nil
}

// craftCartographyName is a craft at the cartography table with the name box.
func (p *Player) craftCartographyName(a *protocol.CraftRecipeOptionalStackRequestAction) (uint8, []slotRef) {
	st := &p.requests
	if st.craft.active || len(st.craft.results) != 0 {
		return protocol.ItemStackResponseStatusRequestAlreadyInProgress, nil
	}
	var name string
	if i := int(a.FilterStringIndex); i >= 0 && i < len(st.filter) {
		name = st.filter[i]
	}
	if utf8.RuneCountInString(name) > int(p.Tuning(TuneAnvilNameLength)) {
		return protocol.ItemStackResponseStatusInvalidCraftRequest, nil
	}
	return p.cartographyCraft(a.RecipeNetworkID, 1, name), nil
}

// cartographySlot is one of the table's two slots as a craft uses it.
type cartographySlot struct {
	container byte
	slot      byte
	item      ItemStack
}

// cartographyCraft is BDS 1.26.60's cartography craft result, for both craft
// actions: with the input slot empty the second slot's item is the input; with nothing
// else beside it a map or empty map is only renamed; otherwise the recipe with the network
// ID is crafted from the two items. The result takes the name, or loses its name for none.
// Each craft uses one item from each slot that has one.
func (p *Player) cartographyCraft(id uint32, times byte, name string) uint8 {
	st := &p.requests
	c := &st.craft
	in := cartographySlot{protocol.ContainerCartographyInput, cartographyInputSlot, st.work.ui[cartographyInputSlot]}
	add := cartographySlot{protocol.ContainerCartographyAdditional, cartographyAdditionalSlot, st.work.ui[cartographyAdditionalSlot]}
	if in.item.Empty() {
		in, add = add, cartographySlot{}
	}
	if in.item.Empty() {
		return protocol.ItemStackResponseStatusInvalidCraftRequest
	}
	var r *crafting.Recipe
	var made ItemStack
	switch {
	case add.item.Empty() && (in.item.Name == itemname.FilledMap || in.item.Name == itemname.EmptyMap):
		made = mapResult(in.item)
	default:
		var status uint8
		if r, made, status = p.cartographyRecipe(id, in.item, add.item); status != protocol.ItemStackResponseStatusOK {
			return status
		}
	}
	c.active, c.times = true, times
	c.slots = append(c.slots, expectedSlot{container: in.container, slot: in.slot, item: in.item, left: times})
	if !add.item.Empty() {
		c.slots = append(c.slots, expectedSlot{container: add.container, slot: add.slot, item: add.item, left: times})
	}
	if r != nil {
		if status := p.startResults(r, false); status != protocol.ItemStackResponseStatusOK {
			return status
		}
	} else {
		c.results = append(c.results, craftResult{stack: made, left: int32(made.Count) * int32(times)})
	}
	for i := range c.results {
		c.results[i].stack = withName(c.results[i].stack, name)
	}
	// As at a table: the client is sent the item the server made.
	st.refresh = true
	return protocol.ItemStackResponseStatusOK
}

// cartographyRecipe finds the recipe with a network ID for the table's two items: one of the
// map recipes, whose result it gives, or a cartography table recipe that fits them (paper
// into an empty map, with a compass a locator map), returned to be crafted.
func (p *Player) cartographyRecipe(id uint32, in, add ItemStack) (*crafting.Recipe, ItemStack, uint8) {
	if u, special := p.s.Recipes().Special(id); special && p.hasRecipe(id) {
		result := p.s.mapRecipeResult(u)
		if u == mapLockCartography {
			result = p.mapLock
		}
		if result == nil || u == mapExtendRecipe || u == mapCloneRecipe || u == mapUpgradeRecipe {
			return nil, ItemStack{}, protocol.ItemStackResponseStatusFailedToFindRecipeByNetId
		}
		made, status := result([]ItemStack{in, add})
		return nil, made, status
	}
	r, ok := p.s.Recipes().Recipe(id)
	if !ok || r.Block != cartographyRecipes || !p.hasRecipe(id) {
		return nil, ItemStack{}, protocol.ItemStackResponseStatusFailedToFindRecipeByNetId
	}
	if !r.Fits(crafting.Grid{Items: []crafting.Item{p.craftItem(in), p.craftItem(add)}, Width: 2}) {
		return nil, ItemStack{}, protocol.ItemStackResponseStatusMismatchedRecipeForInputGridItems
	}
	return r, ItemStack{}, protocol.ItemStackResponseStatusOK
}
