package player

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// A player using an item on a mob: the mob's minecraft:interact (the entity library picks
// the interaction, starts its cooldown and fires on_interact, so a sheep turns sheared), then
// the item work the interaction's JSON asks for, which is the engine's. Shearing sheep, snow
// golems, bogged and mooshrooms, and milking cows, goats and mooshrooms, all go through
// here; a mob a bucket takes is taken first (mob_bucket.go). transform_to_item gives its item
// as a bucket fills (takeFilled); how BDS's interaction hands it over was not read.
//
// Done of the item work: hurt_item, use_item, transform_to_item, spawn_items, add_items,
// play_sounds, swing, health_amount, admire, barter, equip_item_slot and drop_item_slot (an inventory slot number or an equipment
// slot such as "slot.armor.body", where wolf armour goes) and repair_entity_item. Not done: particles, vibration (game events) and interact_text.
//
// Spawned items are BDS 1.26.60's (the interact runtime): each item of the table
// appears y_offset above the mob's feet, with the item's own spawn speed (ItemActor's
// constructor: up 0.2, sideways up to 0.1 each way) plus a push of (r1-r2)*0.1,
// r3*0.05, (r4-r5)*0.1, and a 10 tick pick-up delay. y_offset's default of 1 is Mojang's
// documented default, not read from BDS.

// interaction is the item work of one minecraft:interact interaction.
type interaction struct {
	UseItem bool `json:"use_item"`
	// Admire and Barter hand the held item to the mob's admire_item and barter
	// (mob_piglin.go).
	Admire bool `json:"admire"`
	Barter bool `json:"barter"`
	// HealthAmount heals the mob (an iron ingot repairs an iron golem by 25).
	HealthAmount float32 `json:"health_amount"`
	// TransformToItem is what the used item becomes, as "name:aux".
	TransformToItem string          `json:"transform_to_item"`
	HurtItem        int32           `json:"hurt_item"`
	Swing           bool            `json:"swing"`
	PlaySounds      json.RawMessage `json:"play_sounds"`
	// EquipItemSlot puts the held item in that inventory slot; DropItemSlot drops what the
	// slot holds DropItemYOffset above the mob's feet.
	EquipItemSlot   string   `json:"equip_item_slot"`
	DropItemSlot    string   `json:"drop_item_slot"`
	DropItemYOffset *float32 `json:"drop_item_y_offset"`
	// RepairEntityItem takes Amount damage off what the mob wears in Slot.
	RepairEntityItem *struct {
		Slot   string `json:"slot"`
		Amount int32  `json:"amount"`
	} `json:"repair_entity_item"`
	SpawnItems *struct {
		Table   string   `json:"table"`
		YOffset *float32 `json:"y_offset"`
	} `json:"spawn_items"`
	// AddItems is a loot table whose items the player gets (a mooshroom's stew).
	AddItems struct {
		Table string `json:"table"`
	} `json:"add_items"`
	// markVariant is the mob's mark variant before on_interact ran, which takes the flower a
	// mooshroom was fed; add_items still gives that flower's stew.
	markVariant int32
}

// The spawned items' numbers.
const (
	// spawnItemsYOffset is y_offset's default.
	spawnItemsYOffset = 1
	// spawnPushSide and spawnPushUp scale the push each spawned item gets.
	spawnPushSide = 0.1
	spawnPushUp   = 0.05
)

// sounds reads play_sounds, one name or a list.
func (it *interaction) sounds() []string {
	if len(it.PlaySounds) == 0 {
		return nil
	}
	var one string
	if json.Unmarshal(it.PlaySounds, &one) == nil {
		return []string{one}
	}
	var list []string
	_ = json.Unmarshal(it.PlaySounds, &list)
	return list
}

// interactMob runs the player's interaction with the mob, if one applies.
func (p *Player) interactMob(o *Mob, d *protocol.UseItemOnEntityTransactionData) {
	if !p.selectSlot(d.HotBarSlot, d.HeldItem.Stack.NetworkID) {
		p.sendHeld()
		p.flush()
		return
	}
	r := p.entity.Region()
	if r == nil || p.entity.Position().Sub(o.entity.Position()).Len() > attackRangeCreative {
		return
	}
	mark := o.m.MarkVariant()
	raw, ok := o.m.Interact(actorOf(p.entity))
	if !ok {
		p.mobInteractions(r, o)
		return
	}
	it := interaction{markVariant: mark}
	if err := json.Unmarshal(raw, &it); err != nil {
		p.s.log.Debug("mob interact", "err", err)
		return
	}
	// As BDS: any interaction a mob accepts makes it persistent, so fed, sheared or
	// milked farm animals never despawn.
	o.m.SetPersistent()
	p.runInteraction(r, o, it)
	p.flush()
}

// mobInteractions are the components' interactions after minecraft:interact, in BDS
// 1.26.60's PlayerInteractionSystem order (actor/mob/tame.go), after BDS's dye
// (mob_interact.go): bucketable, tameable, trusting,
// ageable, healable and breedable, bribeable, leashable, nameable, spawn egg, tamemount, rideable,
// sittable, trading, giveable, then the open inventory. The first that applies wins, and makes
// the mob persistent.
// Piglins and piglin brutes, as BDS, offer only the components' interactions: no dye
// before them and no open inventory after them, though their inventory is not private.
func (p *Player) mobInteractions(r *world.Region, o *Mob) {
	piglin := componentsOnly(o.m.Type())
	accepted := (!piglin && p.dyeMob(o)) || p.bucketMob(r, o) || p.tameMob(o) || p.trustMob(o) || p.feedMob(o) || p.bribeMob(o) ||
		p.leashMob(o) || p.leashToMob(o) || p.nameMob(o) || p.eggOnMob(o) || p.feedMount(o) || p.mountMob(o) || p.sitMob(o) ||
		p.openTrade(r, o) || p.giveMob(o) || (!piglin && p.mayOpenMob(o))
	if accepted {
		// As BDS: a mob that accepts a player's interaction (fed, leashed, named, ridden,
		// traded with) becomes persistent and never despawns.
		o.m.SetPersistent()
	}
}

// componentsOnly reports the mob types whose right-click offers nothing but the
// components' interactions, matching BDS: piglins and piglin brutes.
func componentsOnly(typ string) bool {
	return typ == entityname.Piglin || typ == entityname.PiglinBrute
}

// runInteraction does the item work of a minecraft:interact that applied: spawn_items,
// play_sounds, hurt_item, transform_to_item or use_item, then add_items, and swing.
func (p *Player) runInteraction(r *world.Region, o *Mob, it interaction) {
	at := o.entity.Position()
	p.spawnInteractItems(r, o, it)
	p.dropInteractSlot(r, o, it)
	p.repairInteractSlot(o, it)
	if it.HealthAmount != 0 && !o.m.Dead() {
		o.m.SetHealth(o.m.HealthValue() + it.HealthAmount)
	}
	for _, name := range it.sounds() {
		playSound(r, world.BlockAt(at), soundEvent{name: name, pos: at, extra: -1, entity: o.m.Type(), actor: o.entity.UniqueID()}, nil)
	}
	if it.HurtItem > 0 && !p.creative() {
		p.hurtHeld(it.HurtItem)
	}
	p.handOver(o, it)
	switch name, ok := itemByAux(it.TransformToItem); {
	case p.equipInteractSlot(o, it):
	case it.TransformToItem != "" && ok:
		p.takeFilled(ItemStack{Name: name, Count: 1, netID: p.s.stackIDs.Add(1)})
	case it.UseItem:
		p.useUpHeld()
	}
	p.addInteractItems(r, o, it)
	if it.Swing {
		r.Broadcast(p.eyeBlock(), &packet.Animate{
			ActionType: packet.AnimateActionSwingArm, EntityRuntimeID: p.runtimeID, SwingSource: packet.AnimateSwingSourceInteract,
		}, p.viewer)
	}
}

// spawnInteractItems rolls the interaction's spawn_items table and throws the items out
// above the mob.
func (p *Player) spawnInteractItems(r *world.Region, o *Mob, it interaction) {
	if it.SpawnItems == nil || it.SpawnItems.Table == "" {
		return
	}
	y := float32(spawnItemsYOffset)
	if it.SpawnItems.YOffset != nil {
		y = *it.SpawnItems.YOffset
	}
	p.s.throwInteractLoot(r, o, it.SpawnItems.Table, y)
}

// addInteractItems rolls the interaction's add_items table for the player, after the used item
// is gone, so a last bowl leaves its slot free for the stew. What does not fit is dropped.
func (p *Player) addInteractItems(r *world.Region, o *Mob, it interaction) {
	if it.AddItems.Table == "" || p.s.entityLoot == nil {
		return
	}
	c := o.lootContext(r)
	c.MarkVariant = it.markVariant
	for _, d := range p.s.entityLoot.Roll(it.AddItems.Table, c, nil) {
		for _, st := range p.s.lootStacks(d) {
			p.giveOrDrop(p.s.freshStack(st))
		}
	}
}

// throwInteractLoot rolls a loot table for the mob and throws the items out up above its
// feet; dispensers shearing a mob use it too. Nothing for no table.
func (s *Host) throwInteractLoot(r *world.Region, o *Mob, table string, up float32) {
	if table == "" || s.entityLoot == nil {
		return
	}
	from := o.entity.Position().Add(mgl32.Vec3{0, up, 0})
	for _, d := range s.entityLoot.Roll(table, o.lootContext(r), nil) {
		for _, st := range s.lootStacks(d) {
			s.spawnInteractDrop(r, st, from)
		}
	}
}

// spawnInteractDrop throws out one item of an interaction's spawn_items at from: the item's
// spawn speed plus the interaction's push.
func (s *Host) spawnInteractDrop(r *world.Region, it ItemStack, from mgl32.Vec3) {
	vel := mgl32.Vec3{
		dropDrift() + (rand.Float32()-rand.Float32())*spawnPushSide, //nolint:gosec // an item's scatter, not a secret
		dropUp + rand.Float32()*spawnPushUp,                         //nolint:gosec // an item's scatter, not a secret
		dropDrift() + (rand.Float32()-rand.Float32())*spawnPushSide, //nolint:gosec // an item's scatter, not a secret
	}
	s.spawnItemFor(r, s.freshStack(it), from, vel, mobDropDelay, 0)
}

// nameMob is a renamed name tag used on a mob, NameableComponent's interaction (1.26.60
// getInteraction, its callback): the mob takes the tag's custom name
// (nameEntity: name, flag, persistent, name actions) and the player uses the item up
// (so not in creative). A name tag without a custom name does nothing, as
// does a mob without minecraft:nameable. True if the mob was named.
func (p *Player) nameMob(o *Mob) bool {
	held := p.inventory.Held()
	if held.Name != itemname.NameTag || o.gone || o.m.Dead() {
		return false
	}
	name := held.CustomName()
	if name == "" || !o.m.Name(name) {
		return false
	}
	p.useUpHeld()
	p.flush()
	return true
}

// equipInteractSlot is equip_item_slot: one of the held item goes into the mob's inventory
// slot, which runs the equip slot's on_equip (a saddle saddles a horse). The held item is
// used up as use_item does; whether BDS keeps it in creative was not read.
func (p *Player) equipInteractSlot(o *Mob, it interaction) bool {
	held := p.inventory.Held()
	if it.EquipItemSlot == "" || held.Empty() {
		return false
	}
	one := held
	one.Count = 1
	if slot, ok := mob.EquipSlotByName(it.EquipItemSlot); ok {
		// An equipment slot (wolf armour or a harness on the body); the armour is shown by
		// syncAttrs. What the slot held goes back to the player, as BDS swaps it.
		worn := o.items.stacks[slot]
		o.setItem(slot, one)
		p.useUpHeld()
		p.awardTNTCube(o, one)
		if !worn.Empty() {
			p.giveOrDrop(worn)
		}
		return true
	}
	k, err := strconv.Atoi(it.EquipItemSlot)
	if err != nil || k < 0 || k >= len(o.m.Inventory()) {
		return false
	}
	o.setInventorySlot(k, mobItem(p.s.freshStack(one)))
	p.useUpHeld()
	return true
}

// repairInteractSlot is repair_entity_item: the worn item in the named slot loses amount
// damage (armadillo scutes on wolf armour).
func (p *Player) repairInteractSlot(o *Mob, it interaction) {
	rep := it.RepairEntityItem
	if rep == nil {
		return
	}
	slot, ok := mob.EquipSlotByName(rep.Slot)
	if !ok || o.items.stacks[slot].Empty() {
		return
	}
	st := o.items.stacks[slot]
	o.setItem(slot, withDamage(st, max(st.Damage()-rep.Amount, 0)))
}

// dropInteractSlot is drop_item_slot: what the mob's inventory slot holds drops
// drop_item_y_offset above its feet (BDS 1.26.60's interact runtime through the
// container's slot drop), and the emptied slot runs on_unequip.
func (p *Player) dropInteractSlot(r *world.Region, o *Mob, it interaction) {
	if it.DropItemSlot == "" {
		return
	}
	var st ItemStack
	if slot, ok := mob.EquipSlotByName(it.DropItemSlot); ok {
		if st = o.items.stacks[slot]; st.Empty() {
			return
		}
		o.setItem(slot, ItemStack{})
	} else {
		k, err := strconv.Atoi(it.DropItemSlot)
		inv := o.m.Inventory()
		if err != nil || k < 0 || k >= len(inv) || inv[k].Empty() {
			return
		}
		st = realStack(inv[k])
		o.setInventorySlot(k, behavior.Item{})
	}
	y := float32(0)
	if it.DropItemYOffset != nil {
		y = *it.DropItemYOffset
	}
	p.s.spawnMobDrop(r, st, o.entity.Position().Add(mgl32.Vec3{0, y, 0}))
}

// dyeItemSuffix ends every dye's name.
const dyeItemSuffix = "_dye"

// dyeMob is a dye used on a mob with minecraft:is_dyeable (a sheep, a tamed wolf's collar),
// as BDS 1.26.60 checks it before the components'
// interactions: the dye's colour is 15 less its dye index, and when the mob's colour (actor
// data 3) differs it takes the dye's and one dye is used (not in creative). True if it did.
func (p *Player) dyeMob(o *Mob) bool {
	if o.gone || o.m.Dead() || !o.m.Dyeable() {
		return false
	}
	c, ok := dyeColor(p.inventory.Held().Name)
	if !ok || c == o.m.Color() {
		return false
	}
	o.m.SetColor(c)
	p.useUpHeld()
	p.flush()
	return true
}

// dyeColor is the colour index (white 0 to black 15) of the dye called name.
func dyeColor(name string) (int32, bool) {
	c, ok := strings.CutPrefix(name, "minecraft:")
	if !ok {
		return 0, false
	}
	if c, ok = strings.CutSuffix(c, dyeItemSuffix); !ok {
		return 0, false
	}
	i := slices.Index(dyeColors[:], c)
	return int32(15 - i), i >= 0 //nolint:gosec // below 16
}

// eggOnMob is minecraft:spawn_egg_interaction, matching BDS 1.26.60's interaction: a spawn
// egg of the clicked mob's own type, used on a mob with the component, makes a born baby
// of that type at the mob, persistent as every born actor, named with the egg's custom
// name. The player gets actor event PlayerSpawnedMob with the baby's type ID, and the
// egg is used up (not in creative). True if a baby was made.
func (p *Player) eggOnMob(o *Mob) bool {
	held := p.inventory.Held()
	typ := spawnEggMob(held.Name)
	if typ == "" || typ != o.m.Type() || o.gone || o.m.Dead() || !o.m.HasSpawnEggInteraction() {
		return false
	}
	r := o.entity.Region()
	if r == nil || !p.s.CanSpawnMob(typ) {
		return false
	}
	_, yaw, _, _ := o.m.Rotation()
	baby, ok := p.s.newMob(typ, o.entity.Position(), yaw, definition.InitBorn, "")
	if !ok {
		return false
	}
	baby.m.SetPersistent()
	if name := held.CustomName(); name != "" {
		baby.m.SetNameTag(name)
	}
	o.m.InheritAlone(baby.m)
	if !baby.spawn(r, SpawnEgg) {
		return false
	}
	if t, ok := p.s.reg.EntityTypes.ByName(typ); ok {
		p.entity.Send(actorEventData(p.runtimeID, packet.ActorEventPlayerSpawnedMob, int32(uint8(t.RuntimeID))<<16|1))
	}
	p.useUpHeld()
	p.flush()
	return true
}
