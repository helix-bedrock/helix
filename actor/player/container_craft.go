package player

import (
	"slices"

	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/crafting"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/nbtkey"
)

// The crafting grids, as slots of the UI container in BDS 1.26.60.
const (
	smallGridStart = 28
	smallGridSize  = 4
	smallGridWidth = 2
	largeGridStart = 32
	largeGridSize  = 9
	largeGridWidth = 3
	// craftingTableRecipes is the block tag of the recipes the grids make.
	craftingTableRecipes = "crafting_table"
)

// craftState is what the running request's craft still has to do. It lasts one
// request, as BDS's craft handler state does.
type craftState struct {
	active bool
	// auto is a craft from the recipe book, which takes items from anywhere.
	auto bool
	// waiting holds an auto craft's recipe until its items have been consumed.
	waiting *crafting.Recipe
	times   uint8
	// slots are the grid slots a craft by hand must consume.
	slots []expectedSlot
	// anywhere are the ingredients an auto craft must consume.
	anywhere []expectedAnywhere
	consumed bool
	// used are the items an auto craft has consumed so far, kept only for a recipe whose
	// result takes over their data.
	used []ItemStack
	// results are the items the craft makes.
	results []craftResult
	// after is what the craft does once the whole request has passed.
	after craftAfter
	// trade is a villager trade under way (container_trade.go).
	trade *tradeCraft
}

// expectedSlot is a grid slot and how many of its items must still be consumed.
type expectedSlot struct {
	container byte
	slot      byte
	item      ItemStack
	left      uint8
	// upTo lets the client use less than left: a plugin changed what is taken, and the
	// client still acts on vanilla's sum.
	upTo bool
}

// expectedAnywhere is an ingredient and how many items must still be consumed for it.
type expectedAnywhere struct {
	ingredient crafting.Ingredient
	left       int32
}

// craftResult is a result and how many of it have yet to reach the created output.
type craftResult struct {
	stack ItemStack
	left  int32
}

// CraftEvent fires once a request's recipe has passed BDS's checks, before any item
// is used. Cancel refuses the whole request. Results are what one craft makes;
// changing them changes what the player gets, and the player is sent its items after
// the response, because the client had worked out the recipe's own results. Runs:
// owner of the player's entity.
type CraftEvent struct {
	Cancellable
	Player *Player
	// Recipe is shared: read it, do not change it.
	Recipe *crafting.Recipe
	// Times is how many times the recipe is being made.
	Times uint8
	// Auto says the player used the recipe book rather than filling the grid.
	Auto    bool
	Results []ItemStack
}

// OnCraft listens to crafts before they use any items.
func OnCraft(s *Setup, fn func(e *CraftEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.craftEv, fn, p, opts...)
}

// Recipes returns the recipes now in force. Use Registry.Crafting to change them.
// Runs: any goroutine.
func (s *Host) Recipes() *crafting.Table {
	return s.recipes.Table(s.reg.Crafting.Packet())
}

// craftGrid is the grid of the open window: the crafting table's large one, or the
// small one in the player's own inventory. Other windows have no grid.
func (p *Player) craftGrid() (start, size, width int, ok bool) {
	if !p.window.open {
		return 0, 0, 0, false
	}
	return gridOf(p.window.kind)
}

// gridOf is the crafting grid a kind of window has.
func gridOf(kind ContainerKind) (start, size, width int, ok bool) {
	switch kind {
	case ContainerCraftingTable:
		return largeGridStart, largeGridSize, largeGridWidth, true
	case ContainerInventory:
		return smallGridStart, smallGridSize, smallGridWidth, true
	}
	return 0, 0, 0, false
}

// useCraftingTable is what clicking a crafting table does: it is taken whether or
// not it opens, as with a chest.
func (p *Player) useCraftingTable(r *world.Region, u *BlockUse) bool {
	p.openStation(r, u, ContainerCraftingTable, byte(protocol.ContainerTypeWorkbench))
	return true
}

// useSmithingTable is the same for a smithing table.
func (p *Player) useSmithingTable(r *world.Region, u *BlockUse) bool {
	p.openStation(r, u, ContainerSmithingTable, byte(protocol.ContainerTypeSmithingTable))
	return true
}

// openStation opens the screen of a block with no items of its own, if the player may,
// none is open and no listener stops it.
func (p *Player) openStation(r *world.Region, u *BlockUse, kind ContainerKind, window byte) bool {
	if !p.abilities.Flag(AbilityOpenContainers) || p.window.open {
		return false
	}
	o := windowOpening{kind: kind, window: window, pos: u.Pos, entity: -1}
	if !p.mayOpen(r, &o) {
		return false
	}
	p.showWindow(r, &o)
	p.window.station = p.stationAt(r, u.Pos)
	return true
}

// recipeFor finds a request's recipe, as BDS's checks start. The client names the
// recipe, so one tagged for another block counts as not found: stricter than BDS as
// read, or a grid would smelt ore and cut stone for anyone who asked.
func (p *Player) recipeFor(id uint32) (*crafting.Recipe, uint8) {
	r, ok := p.s.Recipes().Recipe(id)
	if !ok || r.Block != craftingTableRecipes || !p.hasRecipe(id) {
		return nil, protocol.ItemStackResponseStatusFailedToFindRecipeByNetId
	}
	if !p.mayCraftLocked(r) {
		return nil, protocol.ItemStackResponseStatusFailedToFindRecipeByNetId
	}
	if _, size, _, _ := p.craftGrid(); r.Large() && size != largeGridSize {
		return nil, protocol.ItemStackResponseStatusMismatchedCraftingSize
	}
	return r, protocol.ItemStackResponseStatusOK
}

// craftRecipe is a craft by hand: the grid must fit the recipe, and each item in it
// must be consumed once per craft by the actions that follow.
func (p *Player) craftRecipe(a *protocol.CraftRecipeStackRequestAction) (uint8, []slotRef) {
	if p.window.kind == ContainerTrade {
		return p.craftTrade(a.RecipeNetworkID, a.NumberOfCrafts, false), nil
	}
	if p.window.kind == ContainerSmithingTable {
		return p.craftSmithing(a)
	}
	if p.window.kind == ContainerEnchantingTable {
		return p.craftEnchant(a)
	}
	if p.window.kind == ContainerStonecutter {
		return p.craftStonecut(a)
	}
	if p.window.kind == ContainerCartography {
		return p.craftCartography(a)
	}
	if u, ok := p.s.Recipes().Special(a.RecipeNetworkID); ok && p.hasRecipe(a.RecipeNetworkID) {
		return p.craftSpecial(a, u)
	}
	c := &p.requests.craft
	start, size, width, ok := p.craftGrid()
	if !ok {
		return protocol.ItemStackResponseStatusInvalidCraftRequest, nil
	}
	if c.active {
		return protocol.ItemStackResponseStatusRequestAlreadyInProgress, nil
	}
	if a.NumberOfCrafts == 0 {
		return protocol.ItemStackResponseStatusInvalidNumCrafts, nil
	}
	r, status := p.recipeFor(a.RecipeNetworkID)
	if r == nil {
		return status, nil
	}
	work := &p.requests.work
	grid := crafting.Grid{Items: make([]crafting.Item, size), Width: width}
	for i := range size {
		grid.Items[i] = p.craftItem(work.ui[start+i])
	}
	if !r.Fits(grid) {
		return protocol.ItemStackResponseStatusMismatchedRecipeForInputGridItems, nil
	}
	c.active, c.times = true, a.NumberOfCrafts
	for i := range size {
		if s := work.ui[start+i]; !s.Empty() {
			c.slots = append(c.slots, expectedSlot{container: protocol.ContainerCraftingInput, slot: byte(start + i), item: s, left: a.NumberOfCrafts}) //nolint:gosec // slots are small
		}
	}
	return p.startResults(r, false), nil
}

// craftAuto is a craft from the recipe book: the recipe's ingredients must be
// consumed from the grid or the inventory, and the results come after that.
func (p *Player) craftAuto(a *protocol.AutoCraftRecipeStackRequestAction) (uint8, []slotRef) {
	if p.window.kind == ContainerTrade {
		return p.craftTrade(a.RecipeNetworkID, a.NumberOfCrafts, true), nil
	}
	c := &p.requests.craft
	if _, _, _, ok := p.craftGrid(); !ok {
		return protocol.ItemStackResponseStatusInvalidCraftRequest, nil
	}
	if c.active {
		return protocol.ItemStackResponseStatusRequestAlreadyInProgress, nil
	}
	if a.NumberOfCrafts == 0 {
		return protocol.ItemStackResponseStatusInvalidNumCrafts, nil
	}
	r, status := p.recipeFor(a.RecipeNetworkID)
	if r == nil {
		return status, nil
	}
	c.active, c.auto, c.times, c.waiting = true, true, a.NumberOfCrafts, r
	for _, in := range r.Ingredients() {
		if i := slices.IndexFunc(c.anywhere, func(e expectedAnywhere) bool { return e.ingredient == in }); i >= 0 {
			c.anywhere[i].left += int32(a.NumberOfCrafts)
			continue
		}
		c.anywhere = append(c.anywhere, expectedAnywhere{ingredient: in, left: int32(a.NumberOfCrafts)})
	}
	return protocol.ItemStackResponseStatusOK, nil
}

// craftItem is what a recipe reads of a stack.
func (p *Player) craftItem(s ItemStack) crafting.Item { return p.s.craftItem(s) }

// craftItem is what a recipe reads of a stack.
func (s *Host) craftItem(i ItemStack) crafting.Item {
	return container.RecipeItem(s.reg, i)
}

// startResults makes the recipe's results, after listeners had their say.
func (p *Player) startResults(r *crafting.Recipe, auto bool) uint8 {
	st := &p.requests
	c := &st.craft
	if len(c.results) != 0 {
		return protocol.ItemStackResponseStatusRequestAlreadyInProgress
	}
	results := make([]ItemStack, 0, len(r.Output))
	for _, out := range r.Output {
		results = append(results, item.FromNetwork(p.s.reg, out))
	}
	if status := p.keepCraftData(r, results); status != protocol.ItemStackResponseStatusOK {
		return status
	}
	if g := p.s.game; g.craftEv.Has() {
		before := slices.Clone(results)
		e := CraftEvent{Player: p, Recipe: r, Times: c.times, Auto: auto, Results: results}
		g.craftEv.fire(&e)
		if e.Cancelled() {
			return protocol.ItemStackResponseStatusInvalidCraftRequest
		}
		results = e.Results
		if !slices.EqualFunc(before, results, ItemStack.Same) {
			st.refresh = true
		}
	}
	if len(results) == 0 {
		return protocol.ItemStackResponseStatusEmptyCraftResults
	}
	for _, s := range results {
		if s.Empty() {
			return protocol.ItemStackResponseStatusInvalidCraftResultItem
		}
		c.results = append(c.results, craftResult{stack: s, left: int32(s.Count) * int32(c.times)})
	}
	return protocol.ItemStackResponseStatusOK
}

// preCraftAction runs before each action, as BDS's craft handler does: an auto
// craft's results follow its last consume, and a single result goes to the created
// output by itself. A recipe with several results waits for the client to name each.
func (p *Player) preCraftAction(a protocol.StackRequestAction) uint8 {
	c := &p.requests.craft
	if !c.active {
		return protocol.ItemStackResponseStatusOK
	}
	if _, consuming := a.(*protocol.ConsumeStackRequestAction); c.waiting != nil && c.consumed && !consuming {
		r := c.waiting
		c.waiting = nil
		if status := p.startResults(r, true); status != protocol.ItemStackResponseStatusOK {
			return status
		}
	}
	if len(c.results) == 1 && c.results[0].left > 0 {
		return p.createResult(0)
	}
	return protocol.ItemStackResponseStatusOK
}

// createResult puts as much of a result as one slot holds in the created output.
func (p *Player) createResult(i int) uint8 {
	c := &p.requests.craft
	if i >= len(c.results) {
		return protocol.ItemStackResponseStatusInvalidCraftResultIndex
	}
	res := &c.results[i]
	if res.left <= 0 {
		return protocol.ItemStackResponseStatusInvalidCraftResultItem
	}
	out := &p.requests.work.ui[createdOutputSlot]
	if !out.Empty() {
		return protocol.ItemStackResponseStatusFailedToSetCreatedItemOutputSlot
	}
	stackMax := res.stack.MaxStack(p.s.reg)
	if res.stack.Count > stackMax {
		return protocol.ItemStackResponseStatusInvalidCraftResultStackSize
	}
	s := res.stack
	s.Count = uint8(min(res.left, int32(stackMax))) //nolint:gosec // at most a stack
	res.left -= int32(s.Count)
	*out = p.s.freshStack(s)
	return protocol.ItemStackResponseStatusOK
}

// createAction is the client naming a result of a recipe with several.
func (p *Player) createAction(a *protocol.CreateStackRequestAction) (uint8, []slotRef) {
	if !p.requests.craft.active {
		return protocol.ItemStackResponseStatusInvalidCraftRequest, nil
	}
	return p.createResult(int(a.ResultsSlot)), nil
}

// consumeAction takes items out for the craft, which must expect them.
func (p *Player) consumeAction(a *protocol.ConsumeStackRequestAction) (uint8, []slotRef) {
	if !p.requests.craft.active {
		return protocol.ItemStackResponseStatusInvalidCraftRequest, nil
	}
	src, ok := p.validate(a.Source, true)
	if !ok {
		return protocol.ItemStackResponseStatusFailedToValidateSrcSlot, nil
	}
	if a.Count == 0 || a.Count > src.stack.Count {
		return protocol.ItemStackResponseStatusInvalidRemovedAmount, nil
	}
	if !p.mayRemove(src, *src.stack) {
		return protocol.ItemStackResponseStatusCannotConsumeItem, nil
	}
	used := *src.stack
	used.Count = a.Count
	if status := p.consumed(src, used); status != protocol.ItemStackResponseStatusOK {
		return status, nil
	}
	src.stack.Count -= a.Count
	if src.stack.Count == 0 {
		*src.stack = ItemStack{}
	}
	return protocol.ItemStackResponseStatusOK, []slotRef{src}
}

// consumed checks items taken out against what the craft expects.
func (p *Player) consumed(src slotRef, used ItemStack) uint8 {
	c := &p.requests.craft
	if c.trade != nil {
		return p.consumedTrade(src, used)
	}
	if c.auto {
		return p.consumedAnywhere(src, used)
	}
	i := slices.IndexFunc(c.slots, func(e expectedSlot) bool { return e.container == src.kind && e.slot == src.slot })
	if i < 0 {
		return protocol.ItemStackResponseStatusFailedToMatchExpectedSlotConsumedItem
	}
	e := &c.slots[i]
	switch {
	case e.left == 0:
		return protocol.ItemStackResponseStatusItemAlreadyConsumedFromSlot
	case used.Count > e.left:
		return protocol.ItemStackResponseStatusConsumedTooMuchFromSlot
	case !e.item.StacksWith(used) || !e.item.HoldsSame(used):
		return protocol.ItemStackResponseStatusMismatchSlotExpectedConsumedItem
	}
	e.left -= used.Count
	return protocol.ItemStackResponseStatusOK
}

// consumedAnywhere is the same for an auto craft: the grid or the inventory, and
// never an enchanted, worn or locked item, as the recipe book leaves those alone (a locked
// item fails BDS's check).
func (p *Player) consumedAnywhere(src slotRef, used ItemStack) uint8 {
	c := &p.requests.craft
	if src.kind != protocol.ContainerCraftingInput && src.kind != containerCombined {
		return protocol.ItemStackResponseStatusConsumedItemNotAllowed
	}
	found := false
	item := p.craftItem(used)
	if _, enchanted := used.Tag[nbtkey.Ench]; !enchanted && used.Damage() == 0 && !itemLocked(used) {
		for i := range c.anywhere {
			e := &c.anywhere[i]
			if !e.ingredient.Matches(item) {
				continue
			}
			found = true
			if e.left >= int32(used.Count) {
				e.left -= int32(used.Count)
				c.consumed = true
				if c.waiting != nil && c.waiting.KeepsData {
					c.used = append(c.used, used)
				}
				return protocol.ItemStackResponseStatusOK
			}
		}
	}
	if found {
		return protocol.ItemStackResponseStatusConsumedTooMuchFromSlot
	}
	return protocol.ItemStackResponseStatusFailedToMatchExpectedAllowedAnywhereConsumedItem
}

// finishCraft is BDS's end of a craft: every result must have been made and every
// expected item used, or the request is refused.
func (p *Player) finishCraft() uint8 {
	c := &p.requests.craft
	if !c.active {
		return protocol.ItemStackResponseStatusOK
	}
	for _, r := range c.results {
		if r.left > 0 {
			return protocol.ItemStackResponseStatusResultTransferFailed
		}
	}
	for _, e := range c.slots {
		if e.left != 0 && !e.upTo {
			return protocol.ItemStackResponseStatusExpectedItemSlotNotFullyConsumed
		}
		if e.upTo && !p.restStays(e) {
			return protocol.ItemStackResponseStatusMismatchSlotExpectedConsumedItem
		}
	}
	for _, e := range c.anywhere {
		if e.left != 0 {
			return protocol.ItemStackResponseStatusExpectedAnywhereItemNotFullyConsumed
		}
	}
	if c.trade != nil && !c.trade.done() {
		return protocol.ItemStackResponseStatusExpectedItemSlotNotFullyConsumed
	}
	return protocol.ItemStackResponseStatusOK
}

// restStays reports whether what the craft left of a slot's items is still in it, not moved
// elsewhere by the same request: the slot's count is set once the request has passed.
func (p *Player) restStays(e expectedSlot) bool {
	ref, ok := p.slot(&p.requests.work, e.container, e.slot)
	return ok && ref.stack.Count == e.left && (e.left == 0 || ref.stack.StacksWith(e.item))
}

// Recipes that keep an item's data (BDS's user data shapeless recipes) and what they do with
// them: the result takes over all the data of the shulker box or storage item (a bundle) in
// the grid, so what it holds and its name stay. Other items such recipes take, a harness or
// a cushion, hand on nothing.

// handsOnData reports whether a recipe that keeps an item's data takes it from this item.
func (s *Host) handsOnData(it ItemStack) bool {
	return !it.Empty() && (item.ShulkerBox(it.Name) || s.storageItem(it))
}

// keepData puts the data of the inputs' box or bundle on a recipe's results. False means the
// inputs do not all hold the same, so that several crafts at once would make one item's
// contents twice and lose another's: Helix's own rule, beyond BDS, which copies the last.
func (s *Host) keepData(results, inputs []ItemStack) bool {
	var from ItemStack
	for _, it := range inputs {
		if !s.handsOnData(it) {
			continue
		}
		if !from.Empty() && (!from.StacksWith(it) || len(from.Holds) != 0 || len(it.Holds) != 0) {
			return false
		}
		from = it
	}
	if from.Empty() {
		return true
	}
	for i := range results {
		out := &results[i]
		if len(from.Tag) != 0 {
			out.Tag = cloneTag(from.Tag)
		}
		// The new item gets a container ID of its own once it is in a slot.
		out.Holds, out.HoldsWeight, out.StorageID = from.Holds, from.HoldsWeight, 0
	}
	return true
}

// keepCraftData is keepData for a player's craft: from the grid, or from what the recipe
// book's craft has consumed, which must then be everything it needs.
func (p *Player) keepCraftData(r *crafting.Recipe, results []ItemStack) uint8 {
	if !r.KeepsData {
		return protocol.ItemStackResponseStatusOK
	}
	st := &p.requests
	c := &st.craft
	inputs := c.used
	if !c.auto {
		for _, e := range c.slots {
			inputs = append(inputs, e.item)
		}
	}
	for _, e := range c.anywhere {
		if e.left != 0 {
			return protocol.ItemStackResponseStatusExpectedAnywhereItemNotFullyConsumed
		}
	}
	if !p.s.keepData(results, inputs) {
		return protocol.ItemStackResponseStatusInvalidCraftRequest
	}
	// The client works out the plain result, so it is sent the item the server made.
	st.refresh = true
	return protocol.ItemStackResponseStatusOK
}
