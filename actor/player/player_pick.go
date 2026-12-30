package player

import (
	"maps"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/block/sign"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// eggOfMob is the spawn egg of each mob whose egg is not named after it.
var eggOfMob = map[string]string{
	entityname.EvocationIllager: itemname.EvokerSpawnEgg,
	entityname.Tropicalfish:     itemname.TropicalFishSpawnEgg,
	entityname.VillagerV2:       itemname.VillagerSpawnEgg,
	entityname.ZombieVillagerV2: itemname.ZombieVillagerSpawnEgg,
}

// spawnEggOf is the spawn egg of the mob type typ, "" when it has none.
func (s *Host) spawnEggOf(typ string) string {
	egg, ok := eggOfMob[typ]
	if !ok {
		egg = typ + item.SpawnEggSuffix
	}
	if _, ok := s.reg.Items.ByName(egg); !ok {
		return ""
	}
	return egg
}

// pickedActorItem is the item picking an entity gives, as BDS's fixed table by entity type
// makes it: a boat or minecart gives its own item, an armor stand, painting or end crystal
// its item, any other mob its spawn egg. Players, items, projectiles, item frames and leash
// knots give nothing. With data, a chest boat or chest minecart carries its contents, unless
// they are more than a client may be sent (item.ClientDataLimit; Helix's own rule).
func (s *Host) pickedActorItem(owner any, withData bool) (ItemStack, bool) {
	var (
		name  string
		chest *Chest
	)
	switch o := owner.(type) {
	case *Boat:
		if o.gone {
			return ItemStack{}, false
		}
		name, chest = boatItemName(o.wood, o.chest != nil), o.chest
	case *Minecart:
		if o.gone {
			return ItemStack{}, false
		}
		name = o.spec.id
		if name == nameChestMinecart {
			chest = o.chest
		}
	case *Painting:
		name = itemname.Painting
	case *EndCrystal:
		name = itemname.EndCrystal
	case *Mob:
		if o.gone {
			return ItemStack{}, false
		}
		typ := o.m.Type()
		if typ == entityname.ArmorStand {
			name = itemname.ArmorStand
		} else {
			name = s.spawnEggOf(typ)
		}
	}
	if name == "" {
		return ItemStack{}, false
	}
	if _, ok := s.reg.Items.ByName(name); !ok {
		return ItemStack{}, false
	}
	stack := ItemStack{Name: name, Count: 1}
	if withData && chest != nil {
		items := []any{}
		for i, it := range chest.items {
			if !it.Empty() {
				items = append(items, it.NBT(i, true))
			}
		}
		stack.Tag = map[string]any{
			nbtkey.Items:   items,
			nbtkey.Display: map[string]any{nbtkey.Lore: []any{pickDataLore}},
		}
		if !stack.Fits() {
			stack.Tag = nil
		}
	}
	return stack, true
}

// handleActorPick is BDS's handler for picking an entity. Like BDS it checks no reach and
// reads the hotbar slot from the player, not the packet. A creative player gets the item; any
// other player only selects a matching stack already carried.
func handleActorPick(p *Player, pk *packet.ActorPickRequest) {
	if p.entity == nil || p.dead() {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	stack, ok := p.s.pickedActorItem(p.s.entityByID(r, behavior.ID(pk.EntityUniqueID)), pk.WithData)
	if !ok {
		return
	}
	stack = p.s.freshStack(stack)
	inv := &p.inventory
	if inv.findPicked(stack) == int(inv.held) {
		return
	}
	if !inv.pick(stack, p.creative()) {
		return
	}
	p.Inventory().SendAll(p, false)
	p.sendHotBar()
	p.sendEquipment()
}

// How far from a block BDS lets a player pick it, change a structure block there or use the dialogue of an NPC
// standing in it, measured to the block's corner.
const (
	pickReach         = 8.7
	pickReachCreative = 14.0
)

// inPickReach reports whether the player is within pick reach of a block. Runs: the player's region.
func (p *Player) inPickReach(pos cube.Pos) bool {
	reach := float32(pickReach)
	if p.creative() {
		reach = pickReachCreative
	}
	return p.entity.Position().Sub(blockVec(pos)).Len() <= reach
}

// unpickable blocks answer no to BDS's pick check.
var unpickable = map[string]bool{
	blockname.Air: true, blockname.Fire: true, blockname.SoulFire: true,
}

// pickedAs is the item of each block that looks like another's: what is lit or powered gives
// the plain item. BDS's block classes override their pick item for these; the names here are
// read from Helix's block list, not from each override.
var pickedAs = map[string]string{
	blockname.StandingBanner: itemname.Banner, blockname.WallBanner: itemname.Banner,
	blockname.PoweredRepeater:         itemname.Repeater,
	blockname.PoweredComparator:       itemname.Comparator,
	blockname.LitFurnace:              blockname.Furnace,
	blockname.LitSmoker:               blockname.Smoker,
	blockname.LitBlastFurnace:         blockname.BlastFurnace,
	blockname.LitRedstoneLamp:         blockname.RedstoneLamp,
	blockname.LitRedstoneOre:          blockname.RedstoneOre,
	blockname.LitDeepslateRedstoneOre: blockname.DeepslateRedstoneOre,
	blockname.UnlitRedstoneTorch:      blockname.RedstoneTorch,
	blockname.FrostedIce:              blockname.Ice,
}

// pickedItem is the item picking block gives: one, as BDS makes it.
func (s *Host) pickedItem(block uint32) (ItemStack, bool) {
	name := s.reg.Blocks.Name(block)
	if unpickable[name] {
		return ItemStack{}, false
	}
	planter := item.Planter(name)
	item := name
	as, picked := pickedAs[name]
	single, double := singleSlabName(name)
	switch {
	case picked:
		item = as
	case double:
		item = single
	case sign.IsBlock(name):
		item = s.game.signs.Item(name)
	case planter != "":
		item = planter
	}
	if _, ok := s.reg.Items.ByName(item); !ok {
		return ItemStack{}, false
	}
	stack := ItemStack{Name: item, Count: 1}
	if id, ok := s.reg.Blocks.Block(item); ok {
		stack.Block = map[string]any{nbtkey.BlockName: item, nbtkey.States: s.reg.Blocks.States(id), nbtkey.Version: s.reg.Blocks.Version(id)}
	}
	return stack, true
}

// findPicked is where the inventory holds s: the held slot first, as BDS looks, then in order.
// As BDS, the tag counts, so a block picked with its data is not one picked without.
func (inv *playerItems) findPicked(s ItemStack) int {
	matches := func(o ItemStack) bool {
		return !o.Empty() && o.Name == s.Name && o.Meta == s.Meta && item.TagsEqual(o.Tag, s.Tag)
	}
	if matches(inv.main[inv.held]) {
		return int(inv.held)
	}
	for i := range inv.main {
		if matches(inv.main[i]) {
			return i
		}
	}
	return -1
}

// lockedInSlot says the stack may not leave its slot.
func lockedInSlot(s ItemStack) bool { return s.Lock() == item.LockedInSlot }

// pick is BDS's pick into the inventory. What the inventory holds comes to the hotbar: selected
// there, else swapped with an empty hotbar slot, else with the held slot. Only creative makes
// the item: in an empty hotbar slot, else in the held slot, whose stack moves to an empty slot
// or is lost if there is none. It reports whether anything changed.
func (inv *playerItems) pick(s ItemStack, creative bool) bool {
	free := inv.freeSlot()
	hotbarFree := free >= 0 && free < hotbarSize
	at := inv.findPicked(s)
	switch {
	case at >= 0 && at < hotbarSize:
		inv.held = uint8(at) //nolint:gosec // below hotbarSize
		return true
	case at >= 0:
		to := int(inv.held)
		if hotbarFree {
			to = free
		} else if lockedInSlot(inv.main[to]) {
			return false
		}
		inv.main[at], inv.main[to] = inv.main[to], inv.main[at]
		inv.held = uint8(to) //nolint:gosec // below hotbarSize
		return true
	case !creative:
		return false
	}
	to := int(inv.held)
	if hotbarFree {
		to = free
	} else {
		if lockedInSlot(inv.main[to]) {
			return false
		}
		if free >= 0 {
			inv.main[free] = inv.main[to]
		}
	}
	inv.main[to] = s
	inv.held = uint8(to) //nolint:gosec // below hotbarSize
	return true
}

// handleBlockPick is BDS's handler for picking a block. The hotbar slot is not used: BDS reads
// it from the player. A pick with the block's data (Ctrl + pick block) puts the block
// entity's data on the item (withBlockData).
func handleBlockPick(p *Player, pk *packet.BlockPickRequest) {
	if p.entity == nil || p.dead() {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	pos := cube.Pos{int(pk.Position[0]), int(pk.Position[1]), int(pk.Position[2])}
	block, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	stack, ok := p.s.pickedItem(block)
	if !ok {
		return
	}
	// A banner comes with its colour and patterns, as BDS's asItemInstance gives it.
	stack = bannerDrops(r, pos, []ItemStack{stack})[0]
	if pk.AddBlockNBT {
		stack = withBlockData(r, pos, stack)
	}
	creative := p.creative()
	if !p.inPickReach(pos) {
		return
	}
	stack = p.s.freshStack(stack)
	inv := &p.inventory
	if inv.findPicked(stack) == int(inv.held) {
		// Already in hand: nothing changes.
		return
	}
	if !inv.pick(stack, creative) {
		return
	}
	// BDS sends GuiDataPickItem with the item's localised name before the inventory. Helix
	// has no localised names, so it sends none and leaves the name to the client, which shows
	// it when the held item changes (as PowerNukkitX does).
	p.Inventory().SendAll(p, false)
	p.sendHotBar()
	p.sendEquipment()
}

// pickDataLore is the lore BDS puts on a block picked with its data.
const pickDataLore = "(+DATA)"

// pickDataDropped are the keys BDS leaves out of a block entity saved onto an item: where
// it is and what it is, which the placed block gives anew.
var pickDataDropped = [...]string{nbtkey.ID, nbtkey.X, nbtkey.Y, nbtkey.Z, nbtkey.IsMovable}

// itemOnlyTags are an item's own tags, never a block entity's, so a block item holding
// only these carries no block data.
var itemOnlyTags = map[string]bool{
	nbtkey.Display: true, nbtkey.RepairCost: true, nbtkey.Ench: true, nbtkey.ItemLock: true,
	nbtkey.KeepOnDeath: true, nbtkey.CanPlaceOn: true, nbtkey.CanDestroy: true, nbtkey.Damage: true,
}

// withBlockData is a stack picked with the data of the block entity at pos, as BDS: the
// entity's save without its place and kind (a chest's partner and a bed's colour too)
// becomes the item's whole tag, with "(+DATA)" as its lore. A container's items come along;
// the client gets them as it gets a shulker box's (networkTag). Only creative players can
// get such an item: the pick makes a new one only for them. Data more than a client may be
// sent (item.ClientDataLimit) stays behind: Helix's own rule, beyond BDS, whose item would
// lock its holder out. Runs: owner of the chunk of pos.
func withBlockData(r *world.Region, pos cube.Pos, s ItemStack) ItemStack {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return s
	}
	tag := maps.Clone(be.SaveData(pos))
	for _, k := range pickDataDropped {
		delete(tag, k)
	}
	switch be.(type) {
	case *Chest:
		delete(tag, nbtkey.PairX)
		delete(tag, nbtkey.PairZ)
	case *bedEntity:
		delete(tag, bedColorTag)
	}
	if len(tag) == 0 {
		return s
	}
	tag[nbtkey.Display] = map[string]any{nbtkey.Lore: []any{pickDataLore}}
	picked := s
	picked.Tag = tag
	if !picked.Fits() {
		return s
	}
	return picked
}

// blockDataOf is the block entity data a block item carries: its tag without the item's own
// tags, with any nbtkey.BlockEntityTag compound merged over it, as BDS reads a placed item. Nil
// when it carries none.
func blockDataOf(tag map[string]any) map[string]any {
	var data map[string]any
	for k, v := range tag {
		if itemOnlyTags[k] || k == nbtkey.BlockEntityTag {
			continue
		}
		if data == nil {
			data = map[string]any{}
		}
		data[k] = v
	}
	if extra, ok := tag[nbtkey.BlockEntityTag].(map[string]any); ok && len(extra) > 0 {
		if data == nil {
			data = map[string]any{}
		}
		maps.Copy(data, extra)
	}
	return data
}

// placeBlockData gives the block entity a block item made the data the item carries, as
// BDS loads a placed item's tag into its block entity. A container takes the items and,
// for a named item, the name; any other block entity is loaded again from its new save with
// the data over it, so it keeps its place and kind. Shulker boxes and decorated pots take
// theirs elsewhere. Runs: owner of the chunk of the placement.
func (s *Host) placeBlockData(r *world.Region, pl *Placement) {
	data := blockDataOf(pl.Item.Tag)
	if data == nil {
		return
	}
	be, ok := r.BlockEntity(pl.Pos)
	if !ok {
		return
	}
	if c, ok := be.(*Chest); ok {
		c.Warm(pl.Pos)
		for _, item := range item.Compounds(data[nbtkey.Items]) {
			if slot, ok := item[nbtkey.Slot].(uint8); ok && int(slot) < len(c.items) {
				c.items[slot] = s.loadedItem(item)
			}
		}
		if name, ok := data[nbtkey.CustomName].(string); ok {
			if c.saved == nil {
				c.saved = map[string]any{}
			}
			c.saved[nbtkey.CustomName] = name
		}
		c.changed = true
		r.SaveBlockEntity(pl.Pos)
		return
	}
	base := be.SaveData(pl.Pos)
	saved := maps.Clone(base)
	maps.Copy(saved, data)
	for _, k := range pickDataDropped {
		if v, ok := base[k]; ok {
			saved[k] = v
		} else {
			delete(saved, k)
		}
	}
	fresh, ok := s.blockEntityMaker(r).Load(pl.Pos, saved)
	if !ok || fresh == nil {
		return
	}
	r.SetBlockEntity(pl.Pos, fresh)
	if placed, ok := fresh.(world.BlockEntityPlacer); ok {
		placed.BlockEntityPlaced(r, pl.Pos)
	}
}
