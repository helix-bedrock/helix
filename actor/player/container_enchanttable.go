package player

import (
	"maps"
	"math/rand/v2"
	"slices"

	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/enchant"
	"github.com/helix-bedrock/helix/game/worldmap"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
	wgrand "github.com/helix-bedrock/worldgen/rand"
)

// BDS 1.26.60's enchanting table.
const (
	enchantTableRotation = "rott"
	enchantInputSlot     = 14
	enchantLapisSlot     = 15
	enchantSeedTag       = "EnchantmentSeed"
	// enchantIDBase keeps option IDs clear of the recipes' network IDs, as BDS's shared
	// counter does.
	enchantIDBase = 1 << 30
)

// EnchantOption is one of the three choices of an enchanting table.
type EnchantOption = enchant.Option

// EnchantOptionsFunc makes a table's options for an item. The list may hold any number,
// though the client's screen shows three.
type EnchantOptionsFunc func(p *Player, item ItemStack, shelves int32) []EnchantOption

// EnchantRequirement is what picking one of a table's options asks of a player.
type EnchantRequirement struct {
	// Refuse turns the player away whatever it has.
	Refuse bool
	// MinLevel is the level it must have, Levels what is taken. Lapis is what the material
	// slot must hold and what is taken from it.
	MinLevel, Levels, Lapis int32
}

// EnchantRequireFunc says what picking an option asks of p; place is its place, 1 to 3.
type EnchantRequireFunc func(p *Player, option EnchantOption, place int32) EnchantRequirement

// BookshelvesFunc counts the shelves powering the table at pos.
type BookshelvesFunc func(p *Player, r *world.Region, pos cube.Pos) int32

// AnvilFunc works out what an anvil makes of first and second, with name its new name
// ("" to leave off). A result with no item means it makes nothing.
type AnvilFunc func(p *Player, first, second ItemStack, name string) AnvilResult

// GrindstoneFunc works out what a blockname.Grindstone makes of first and second. A result with no
// item means it makes nothing.
type GrindstoneFunc func(p *Player, first, second ItemStack) GrindstoneResult

// EnchantOptionsEvent fires when a table has worked out its options for an item. Change
// Options to show others. Runs: owner of the player's entity.
type EnchantOptionsEvent struct {
	Player  *Player
	Item    ItemStack
	Options []EnchantOption
}

// OnEnchantOptions listens to a table's options being worked out.
func OnEnchantOptions(s *Setup, fn func(e *EnchantOptionsEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.enchantOptionsEv, fn, p, opts...)
}

// EnchantEvent fires when a player picks an option that passed BDS's checks. Cancel
// refuses it. Change Result to give another item, Levels and Lapis to take others. Runs:
// owner of the player's entity.
type EnchantEvent struct {
	Cancellable
	Player *Player
	Option EnchantOption
	Item   ItemStack
	Result ItemStack
	// Levels and Lapis are 0 in creative, else the option's place.
	Levels, Lapis int32
}

// OnEnchant listens to players enchanting.
func OnEnchant(s *Setup, fn func(e *EnchantEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.enchantEv, fn, p, opts...)
}

// enchantState is the player's enchanting table: BDS's seed, which the options come from
// and which changes each time the player enchants, and the options on show.
type enchantState struct {
	seed    int32
	seeded  bool
	input   int32
	options []EnchantOption
}

// craftAfter is what a craft does once its whole request has passed.
type craftAfter struct {
	// lockedMap is the map a lock made, to join the world's.
	lockedMap *worldmap.Map
	// levels are taken from the player.
	levels int32
	// newSeed gives the player a new enchanting seed.
	newSeed bool
	// experience is spawned where the player is.
	experience int32
	// settle sets the material slot to materialLeft: a plugin changed what is taken, so
	// what the client used is not the answer.
	settle       bool
	materialLeft uint8
	// anvilWear gives the anvil on show its chance to wear.
	anvilWear bool
	// trade is the villager offer traded, its index plus one (0 for none), tradeTimes how
	// often.
	trade      int
	tradeTimes uint8
}

// afterCraft does what the request's craft left to do.
func (p *Player) afterCraft(a craftAfter) {
	if a.lockedMap != nil {
		p.s.maps.Add(a.lockedMap)
	}
	if a.levels != 0 {
		p.SetLevel(p.Level()-a.levels, p.ExperienceProgress())
	}
	if a.settle {
		lapis := &p.inventory.ui[enchantLapisSlot]
		if a.materialLeft == 0 {
			*lapis = ItemStack{}
		} else if !lapis.Empty() {
			lapis.Count = a.materialLeft
		}
	}
	if a.newSeed {
		p.drawEnchantSeed()
	}
	if a.anvilWear && p.entity != nil {
		if r := p.entity.Region(); r != nil {
			p.s.game.sys.AnvilWear(p, r, p.window.pos)
		}
	}
	if a.trade > 0 {
		p.afterTrade(a.trade-1, a.tradeTimes)
	}
	if a.experience > 0 && p.entity != nil {
		if r := p.entity.Region(); r != nil {
			p.s.SpawnExperience(r, p.entity.Position(), a.experience)
		}
	}
}

// enchantTableEntity is an enchanting table's block entity. The client draws the table's
// shape and book from it, so a table without one looks like a broken block.
type enchantTableEntity struct {
	// saved keeps the fields of a loaded table (CustomName, rott...), written back as
	// they were. BDS's tick only turns the book, so rott stays what it was.
	saved map[string]any
}

// SaveData is what BDS saves of a table.
func (e *enchantTableEntity) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(e.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1), enchantTableRotation: float32(0)}
	}
	m[nbtkey.ID] = nbtkey.BlockEntityEnchantTable
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	return m
}

// NetworkData is the same: BDS sends a table as it saves it.
func (e *enchantTableEntity) NetworkData(pos cube.Pos) map[string]any { return e.SaveData(pos) }

// useEnchantingTable is what clicking an enchanting table does.
func (p *Player) useEnchantingTable(r *world.Region, u *BlockUse) bool {
	if p.openStation(r, u, ContainerEnchantingTable, byte(protocol.ContainerTypeEnchantment)) {
		p.enchant.input, p.enchant.options = -1, nil
		p.refreshEnchantOptions()
		p.flush()
	}
	return true
}

// typedSlots reports whether the open window is a furnace, blast furnace, smoker or brewing
// stand: a block whose slots each take only some items, named by their own container IDs.
func (w *windowState) typedSlots() bool {
	switch w.kind {
	case ContainerFurnace, ContainerBlastFurnace, ContainerSmoker, ContainerBrewingStand:
		return true
	}
	return false
}

// holds reports whether the open window, or one just closed (uiKind), has a container's slot.
func (w *windowState) holds(containerID, slot byte) bool {
	kind := w.uiKind()
	switch containerID {
	case protocol.ContainerEnchantingInput:
		return kind == ContainerEnchantingTable && slot == enchantInputSlot
	case protocol.ContainerEnchantingMaterial:
		return kind == ContainerEnchantingTable && slot == enchantLapisSlot
	case protocol.ContainerAnvilInput:
		return kind == ContainerAnvil && slot == container.AnvilFirst
	case protocol.ContainerAnvilMaterial:
		return kind == ContainerAnvil && slot == container.AnvilSecond
	case protocol.ContainerGrindstoneInput:
		return kind == ContainerGrindstone && slot == container.GrindstoneFirst
	case protocol.ContainerGrindstoneAdditional:
		return kind == ContainerGrindstone && slot == container.GrindstoneSecond
	case protocol.ContainerLoomInput:
		return kind == ContainerLoom && slot == loomBannerSlot
	case protocol.ContainerLoomDye:
		return kind == ContainerLoom && slot == loomDyeSlot
	case protocol.ContainerLoomMaterial:
		return kind == ContainerLoom && slot == loomMaterialSlot
	case protocol.ContainerStonecutterInput:
		return kind == ContainerStonecutter && slot == stonecutterSlot
	case protocol.ContainerCartographyInput:
		return kind == ContainerCartography && slot == cartographyInputSlot
	case protocol.ContainerCartographyAdditional:
		return kind == ContainerCartography && slot == cartographyAdditionalSlot
	case protocol.ContainerTradeTwoIngredientOne:
		return kind == ContainerTrade && slot == tradeSlotA
	case protocol.ContainerTradeTwoIngredientTwo:
		return kind == ContainerTrade && slot == tradeSlotB
	case protocol.ContainerBeaconPayment:
		return kind == ContainerBeacon && slot == container.BeaconPayment
	}
	return false
}

// refreshEnchantOptions works out and sends the options when the table's item changed,
// as BDS's container does on a slot change.
func (p *Player) refreshEnchantOptions() {
	if p.window.kind != ContainerEnchantingTable || p.entity == nil {
		return
	}
	item := p.inventory.ui[enchantInputSlot]
	if p.enchant.input == item.NetID {
		return
	}
	p.enchant.input = item.NetID
	var opts []EnchantOption
	if r := p.entity.Region(); r != nil && !item.Empty() {
		opts = p.s.game.sys.EnchantOptions(p, item, p.s.game.sys.Bookshelves(p, r, p.window.pos))
	}
	if g := p.s.game; g.enchantOptionsEv.Has() {
		e := EnchantOptionsEvent{Player: p, Item: item, Options: opts}
		g.enchantOptionsEv.fire(&e)
		opts = e.Options
	}
	p.enchant.options = opts
	p.sendEnchantOptions(opts)
}

// countBookshelves is BDS's count of the bookshelves that power the table at pos.
func (s *Host) countBookshelves(r *world.Region, pos cube.Pos) int32 {
	return s.game.rules().Shelves(func(x, y, z int) string {
		b, ok := r.Block(cube.Pos{pos[0] + x, pos[1] + y, pos[2] + z}, 0)
		if !ok {
			return ""
		}
		return s.reg.Blocks.Name(b)
	})
}

// vanillaBookshelves is BDS's count around a table.
func vanillaBookshelves(p *Player, r *world.Region, pos cube.Pos) int32 {
	return p.s.countBookshelves(r, pos)
}

// vanillaEnchantOptions is BDS's options for the item, from the player's seed.
func vanillaEnchantOptions(p *Player, item ItemStack, shelves int32) []EnchantOption {
	b := p.s.game.book()
	if !b.Takes(item) {
		return nil
	}
	seed, limit := uint32(p.EnchantSeed()), int32(p.Tuning(TuneEnchantMaxShelves)) //nolint:gosec // BDS seeds with the same bits
	return b.Options(seed, item.Name, shelves, limit, p.s.nextOptionID)
}

// nextOptionID numbers an option of an enchanting table. Runs: anywhere.
func (s *Host) nextOptionID() uint32 { return s.enchantIDs.Add(1) + enchantIDBase }

// EnchantItem gives s what a draw at cost gives it, as BDS's loot functions do; treasure
// lets treasure enchantments in. A book becomes an enchanted book. Runs: anywhere.
func (s *Host) EnchantItem(it ItemStack, cost, bonus int32, treasure bool) ItemStack {
	if it.Empty() {
		return it
	}
	b := s.game.book()
	return b.Apply(it, b.Draw(wgrand.NewMT(rand.Uint32()), it.Name, cost, bonus, treasure)) //nolint:gosec // a draw, not a secret
}

// vanillaEnchantRequire is BDS's requirement: outside creative the level must reach the
// option's cost, and its place is both the lapis and the levels taken.
func vanillaEnchantRequire(p *Player, option EnchantOption, place int32) EnchantRequirement {
	if p.creative() {
		return EnchantRequirement{}
	}
	return EnchantRequirement{MinLevel: option.Cost, Levels: place, Lapis: place}
}

// craftEnchant is BDS's enchanting action: the option must be on show and the item there,
// then Systems.EnchantRequire says what it asks of the player.
func (p *Player) craftEnchant(a *protocol.CraftRecipeStackRequestAction) (uint8, []slotRef) {
	st := &p.requests
	c := &st.craft
	if c.active {
		return protocol.ItemStackResponseStatusRequestAlreadyInProgress, nil
	}
	index := p.enchantOptionIndex(a.RecipeNetworkID)
	if index < 0 {
		return protocol.ItemStackResponseStatusFailedToFindRecipeByNetId, nil
	}
	option := p.enchant.options[index]
	item, lapis := st.work.ui[enchantInputSlot], st.work.ui[enchantLapisSlot]
	if item.Empty() {
		return protocol.ItemStackResponseStatusMissingInputItem, nil
	}
	// The options are the item's they were made for. A request that first swaps another
	// item in would put them on that one; a client's own request never does, as it only
	// sees new options once the server has answered.
	if item.NetID != p.enchant.input {
		return protocol.ItemStackResponseStatusFailedToEnchant, nil
	}
	place := int32(index) + 1 //nolint:gosec // a short list
	req := p.s.game.sys.EnchantRequire(p, option, place)
	if status := p.checkEnchantRequirement(req, lapis); status != protocol.ItemStackResponseStatusOK {
		return status, nil
	}
	result, levels, taken, ok := p.enchantResult(option, item, req)
	if !ok {
		return protocol.ItemStackResponseStatusFailedToEnchant, nil
	}
	if result.Empty() {
		return protocol.ItemStackResponseStatusInvalidCraftResultItem, nil
	}
	c.active, c.times = true, 1
	c.after.newSeed, c.after.levels = true, levels
	c.slots = append(c.slots, expectedSlot{container: protocol.ContainerEnchantingInput, slot: enchantInputSlot, item: item, left: 1})
	p.expectLapis(lapis, taken, place)
	c.results = append(c.results, craftResult{stack: result, left: int32(result.Count)})
	// The response only carries a count and an ID, so the client is sent the item the
	// server made rather than left with what it worked out itself.
	st.refresh = true
	return protocol.ItemStackResponseStatusOK, nil
}

// enchantOptionIndex is the index of the option on show with the network ID id, or -1.
func (p *Player) enchantOptionIndex(id uint32) int {
	for i, o := range p.enchant.options {
		if o.NetworkID == id {
			return i
		}
	}
	return -1
}

// checkEnchantRequirement checks the player meets req: not refused, level enough and the
// lapis there.
func (p *Player) checkEnchantRequirement(req EnchantRequirement, lapis ItemStack) uint8 {
	switch {
	case req.Refuse:
		return protocol.ItemStackResponseStatusFailedToEnchant
	case req.MinLevel > p.Level():
		return protocol.ItemStackResponseStatusInsufficientPlayerLevelToEnchant
	case req.Lapis > 0 && (lapis.Empty() || req.Lapis > int32(lapis.Count)):
		return protocol.ItemStackResponseStatusFailedToEnchant
	}
	return protocol.ItemStackResponseStatusOK
}

// enchantResult is the enchanted item, the levels it costs and the lapis taken, after the
// OnEnchant listeners changed them. False if a listener cancelled.
func (p *Player) enchantResult(option EnchantOption, item ItemStack, req EnchantRequirement) (result ItemStack, levels, lapis int32, ok bool) {
	g := p.s.game
	result = item
	result.Count = 1
	result = g.book().Apply(result, enchant.List{Lists: option.Enchants})
	levels, lapis = req.Levels, req.Lapis
	if !g.enchantEv.Has() {
		return result, levels, lapis, true
	}
	e := EnchantEvent{Player: p, Option: option, Item: item, Result: result, Levels: levels, Lapis: lapis}
	g.enchantEv.fire(&e)
	if e.Cancelled() {
		return result, levels, lapis, false
	}
	if !e.Result.Same(result) {
		p.requests.refresh = true
	}
	return e.Result, e.Levels, e.Lapis, true
}

// expectLapis records what the craft takes from the lapis slot. The client takes what
// vanilla would (place, none in creative), so when taken differs it may use anything up
// to the whole slot; the slot is then set to what was asked and sent again.
func (p *Player) expectLapis(lapis ItemStack, taken, place int32) {
	st := &p.requests
	c := &st.craft
	clientPays := place
	if p.creative() {
		clientPays = 0
	}
	taken = max(min(taken, int32(lapis.Count)), 0)
	switch {
	case taken != clientPays:
		if !lapis.Empty() {
			c.slots = append(c.slots, expectedSlot{container: protocol.ContainerEnchantingMaterial, slot: enchantLapisSlot, item: lapis, left: lapis.Count, upTo: true})
		}
		c.after.settle, c.after.materialLeft = true, lapis.Count-uint8(taken) //nolint:gosec // clamped to the slot
		st.refresh = true
	case taken > 0:
		c.slots = append(c.slots, expectedSlot{container: protocol.ContainerEnchantingMaterial, slot: enchantLapisSlot, item: lapis, left: uint8(taken)}) //nolint:gosec // clamped to the slot
	}
}

// EnchantSeed returns the seed the player's table options come from, and gives a player who has
// none yet its first. Runs: the player's region.
func (p *Player) EnchantSeed() int32 {
	if !p.enchant.seeded {
		p.drawEnchantSeed()
	}
	return p.enchant.seed
}

// drawEnchantSeed gives the player a new random seed for its table options.
func (p *Player) drawEnchantSeed() {
	p.enchant.seed, p.enchant.seeded = int32(wgrand.NewMT(rand.Uint32()).Uint32()>>1), true //nolint:gosec // a table's draw, not a secret, and one bit is shifted out
}

// SetEnchantSeed sets the seed and works out a table's options again if one is open.
// Runs: the player's region.
func (p *Player) SetEnchantSeed(seed int32) {
	p.enchant.seed, p.enchant.seeded = seed, true
	p.enchant.input = -1
	p.refreshEnchantOptions()
}

// EnchantOptions returns a copy of the options on show. Runs: the player's region.
func (p *Player) EnchantOptions() []EnchantOption { return slices.Clone(p.enchant.options) }

// SetEnchantOptions shows other options on the player's open table, until the item in it
// changes. An option with no NetworkID gets one. Runs: the player's region.
func (p *Player) SetEnchantOptions(opts []EnchantOption) {
	opts = slices.Clone(opts)
	for i := range opts {
		if opts[i].NetworkID == 0 {
			opts[i].NetworkID = p.s.nextOptionID()
		}
	}
	p.enchant.options = opts
	p.sendEnchantOptions(opts)
}

// sendEnchantOptions tells the client what its table shows.
func (p *Player) sendEnchantOptions(opts []EnchantOption) {
	pk := &packet.PlayerEnchantOptions{Options: make([]protocol.EnchantmentOption, len(opts))}
	for i, o := range opts {
		pk.Options[i] = o.Network()
	}
	p.send(pk)
}

// playSound plays a level sound where the player is, for those who hear it.
func (p *Player) playSound(sound string) {
	if p.entity == nil {
		return
	}
	if r := p.entity.Region(); r != nil {
		pos := p.entity.Position()
		playSound(r, p.eyeBlock(), soundEvent{name: sound, pos: pos, extra: -1}, nil)
	}
}
