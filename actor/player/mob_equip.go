package player

import (
	"math"
	"math/rand/v2"
	"slices"

	"github.com/helix-bedrock/helix/game/crafting"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/nbtnum"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/mob/dragon"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/nbtkey"
)

// Mob equipment and death drops, as BDS 1.26.60 does them.
//
// A mob created (not loaded) rolls its minecraft:equipment table once it has read its
// components, and each item goes where BDS puts it: something wearable in its armour slot, something the
// offhand takes in the offhand, anything else in the main hand. The table's slot drop
// chances are kept for its death.
//
// On death (then the loot system's die event; not compared with 1.26.60 line by line): each slot with a drop chance, or
// an item the mob picked up, may drop: always at a chance of 1 or more, else only when a
// player killed it, at the slot's chance plus 1% per Looting level, worn down at random
// unless it always drops. Then its minecraft:loot table drops, rolled with the killer
// player's Looting, each item 0.05 below the mob's feet. Both need the doMobLoot game rule.
// Experience (minecraft:experience_reward's on_death) drops when its death has run its
// course.

// mobDropDelay is the pick-up delay of a mob's drops (10 ticks).
const mobDropDelay = mob.ThrownDelay

// lootDropBelow is how far under its feet a mob's loot appears (the loot system's -0.05).
const lootDropBelow = -0.05

// equipWearBase is the most a dropped piece of equipment keeps: its durability less 25.
const equipWearBase = 25

// lootingDropBonus is what each Looting level adds to an equipment slot's drop chance.
const lootingDropBonus = 0.01

// mobItems is a mob's real equipment: the stacks, each slot's drop chance, and whether it
// picked the item up (always dropped; saved as the item's WasPickedUp, as BDS).
type mobItems struct {
	stacks [mob.EquipSlots]ItemStack
	drop   [mob.EquipSlots]float32
	picked [mob.EquipSlots]bool
}

// lootRandom is the mob's random as the loot package draws from it.
type lootRandom struct{ r *mob.Random }

func (l lootRandom) Intn(n int32) int32 {
	if l.r == nil {
		if n <= 0 {
			return 0
		}
		return rand.Int32N(n) //nolint:gosec // gameplay randomness
	}
	return l.r.NextInt(n)
}

// Int32N is Intn, for item wear's Unbreaking roll.
func (l lootRandom) Int32N(n int32) int32 { return l.Intn(n) }

func (l lootRandom) Float() float32 {
	if l.r == nil {
		return rand.Float32() //nolint:gosec // gameplay randomness
	}
	return l.r.NextFloat()
}

// lootContext is what the mob's loot rolls depend on.
func (m *Mob) lootContext() *loot.EntityContext {
	c := m.s.lootContext(lootRandom{m.m.Rand()})
	c.OnFire, c.Baby = m.m.FireTicks() > 0, m.m.Flag(behavior.FlagBaby)
	c.Variant, c.MarkVariant, c.Color = m.m.Variant(), m.m.MarkVariant(), m.m.Color()
	c.BoolProperty = m.m.BoolProperty
	return c
}

// firingPos is where the mob's shots start before the projectile's offset: its eyes, the
// witch's drop attach point (matches BDS, whose witch fires from there).
func (m *Mob) firingPos() behavior.Vec3 {
	if m.class().firesFromDrop {
		return m.m.AttachPos(int(AttachDrop))
	}
	return m.m.Eyes()
}

// defaultDropChance is the drop chance of a slot that minecraft:equipment's slot_drop_chance
// does not list, as BDS's slot drop chances default: a quarter, before Looting.
const defaultDropChance = 0.25

// equipFromTable rolls the definition's equipment table once the mob has read its
// components. Runs: the mob's Apply.
func (m *Mob) equipFromTable() {
	cfg, ready := m.m.EquipmentTable()
	if !ready {
		return
	}
	m.needEquip = false
	if cfg == nil || cfg.Table == "" || m.s.entityLoot == nil {
		return
	}
	for _, d := range m.s.entityLoot.Roll(cfg.Table, m.lootContext(), nil) {
		for _, it := range m.s.lootStacks(d) {
			m.setItem(m.s.equipSlotFor(it), it)
		}
	}
	for _, c := range cfg.SlotDropChance {
		if slot, ok := mob.EquipSlotByName(c.Slot); ok {
			m.items.drop[slot] = c.DropChance
		}
	}
	m.sendEquipment()
}

// equipSlotFor is where BDS puts an item: a wearable in its armour
// slot; the illager banner in the chest slot, as a captain wears it (a banner whose Type
// is 1); an item the offhand takes in the offhand; anything else in
// the main hand. Other banners stay on the head (BDS's test for them was not read).
func (s *Host) equipSlotFor(it ItemStack) int {
	t, ok := s.reg.Items.ByName(it.Name)
	switch {
	case ok && t.Wearable:
		return mob.EquipHead + int(t.ArmorSlot)
	case it.Name == itemname.Banner:
		if typ, _ := nbtnum.IntAt(it.Tag, item.BannerTypeTag); typ == item.BannerOminous {
			return mob.EquipChest
		}
		return mob.EquipHead
	case blockfamily.Banner.Has(it.Name):
		return mob.EquipHead
	case ok && t.Offhand:
		return mob.EquipOffhand
	}
	return mob.EquipMainhand
}

// setItem puts a stack in a slot and tells the mob what it now holds.
func (m *Mob) setItem(slot int, it ItemStack) {
	if slot < 0 || slot >= mob.EquipSlots {
		return
	}
	it = m.s.freshStack(it)
	m.items.stacks[slot] = it
	m.m.SetEquipment(slot, mobItem(it))
	if m.entity != nil {
		m.entity.ItemsMoved()
	}
}

// handPacket and armourPacket are the mob's equipment as those who see it get it.
func (m *Mob) handPacket(slot int) *packet.MobEquipment {
	window := byte(protocol.WindowIDInventory)
	if slot == mob.EquipOffhand {
		window = protocol.WindowIDOffHand
	}
	return &packet.MobEquipment{EntityRuntimeID: m.m.RuntimeID(), NewItem: m.items.stacks[slot].NetworkShown(m.s.reg), WindowID: window}
}

func (m *Mob) armourPacket() *packet.MobArmourEquipment {
	a, reg := &m.items.stacks, m.s.reg
	return &packet.MobArmourEquipment{
		EntityRuntimeID: m.m.RuntimeID(), Helmet: a[mob.EquipHead].NetworkShown(reg), Chestplate: a[mob.EquipChest].NetworkShown(reg),
		Leggings: a[mob.EquipLegs].NetworkShown(reg), Boots: a[mob.EquipFeet].NetworkShown(reg), Body: m.bodyItem().NetworkShown(reg),
	}
}

// bodyItem is what the mob shows in its body slot: its body equipment, else the first body
// armour (registry BodyArmor) in its equip slots, as horse armour put in a horse's
// inventory is drawn on the horse (BDS 1.26.60 MobArmorEquipment's Body, packet capture).
func (m *Mob) bodyItem() ItemStack {
	if st := m.items.stacks[mob.EquipBody]; !st.Empty() {
		return st
	}
	inv := m.m.Inventory()
	for k := range min(len(m.m.EquipSlots()), len(inv)) {
		if inv[k].Empty() {
			continue
		}
		if t, ok := m.s.reg.Items.ByName(inv[k].Name); ok && (t.BodyArmor || mob.DyedCarpet(inv[k].Name)) {
			return realStack(inv[k])
		}
	}
	return ItemStack{}
}

// setInventorySlot puts a stack in the mob's inventory slot, running its equip events, and
// shows its body armour again when an equip slot changed.
func (m *Mob) setInventorySlot(k int, it behavior.Item) {
	worn := m.bodyItem()
	m.m.SetInventorySlot(k, it)
	if m.entity != nil {
		m.entity.ItemsMoved()
	}
	if k < len(m.m.EquipSlots()) && m.entity != nil && m.entity.Region() != nil {
		m.sentBody = m.bodyItem()
		m.entity.Send(m.armourPacket())
		if !m.sentBody.Empty() && !m.sentBody.Same(worn) {
			// Horse armour or a carpet is heard as it is put on, on top of what the mob's file plays.
			m.playFrom(packet.SoundEventArmor, mglVec(m.m.BodyCentre()))
		}
	}
}

// playFrom plays a level sound of the mob at at to everyone near. Runs: the mob's region.
func (m *Mob) playFrom(sound string, at mgl32.Vec3) {
	playSound(m.entity.Region(), world.BlockAt(at), soundEvent{name: sound, pos: at, extra: -1, entity: m.m.Type(), actor: m.entity.UniqueID()}, nil)
}

// syncHands shows those who see the mob what its goals put in or took from its hands (a
// witch's potion while it drinks, a fox's pick-up), as BDS broadcasts MobEquipment on every
// hand change, and keeps the stack the engine drops on death in step.
func (m *Mob) syncHands() {
	for _, slot := range [...]int{mob.EquipMainhand, mob.EquipOffhand} {
		now, had := m.m.Equipment(slot), m.items.stacks[slot]
		if now.Name == had.Name && now.Aux == had.Meta && now.Count == int32(had.Count) || now.Empty() && had.Empty() {
			continue
		}
		m.items.stacks[slot] = realStack(now)
		if m.entity != nil && m.entity.Region() != nil {
			m.entity.Send(m.handPacket(slot))
		}
	}
}

// sendEquipment shows those who see the mob all it holds and wears, as BDS broadcasts a new
// mob's: main hand, offhand, then armour, even when empty.
func (m *Mob) sendEquipment() {
	if m.entity == nil {
		return
	}
	m.entity.Send(m.handPacket(mob.EquipMainhand))
	m.entity.Send(m.handPacket(mob.EquipOffhand))
	m.entity.Send(m.armourPacket())
}

// spawnEquipment appends what BDS sends a player right after AddActor: the armour when any
// is worn, then each hand that holds something.
func (m *Mob) spawnEquipment(dst []packet.Packet) []packet.Packet {
	a := &m.items.stacks
	for _, slot := range []int{mob.EquipHead, mob.EquipChest, mob.EquipLegs, mob.EquipFeet, mob.EquipBody} {
		if !a[slot].Empty() || slot == mob.EquipBody && !m.bodyItem().Empty() {
			dst = append(dst, m.armourPacket())
			break
		}
	}
	for _, slot := range []int{mob.EquipMainhand, mob.EquipOffhand} {
		if !a[slot].Empty() {
			dst = append(dst, m.handPacket(slot))
		}
	}
	return dst
}

// lootStacks turns a loot drop into stacks: the item made as the drop says, split into full
// stacks. An item the registry does not know gives nothing.
func (s *Host) lootStacks(d loot.Drop) []ItemStack {
	if _, ok := s.reg.Items.ByName(d.Name); !ok || d.Count <= 0 {
		return nil
	}
	it := item.New(d.Name, 1, 0)
	if d.Smelt {
		if r := s.Recipes().Smelt(crafting.BlockFurnace, s.craftItem(it)); r != nil && len(r.Output) > 0 {
			if out := item.FromNetwork(s.reg, r.Output[0]); !out.Empty() {
				it = item.New(out.Name, 1, out.Meta)
				it.Block = out.Block
			}
		}
	}
	if id, ok := s.reg.Blocks.Block(it.Name); ok && it.Block == nil {
		blocks := s.reg.Blocks
		it.Block = map[string]any{nbtkey.BlockName: blocks.Name(id), nbtkey.States: blocks.States(id), nbtkey.Version: blocks.Version(id)}
	}
	switch {
	case d.Ominous >= 0:
		it.Meta = int16(d.Ominous) //nolint:gosec // a small amplifier
	case d.Data >= 0:
		it.Meta = int16(d.Data) //nolint:gosec // an aux value
	}
	if d.Potion != "" {
		it.Meta = s.potionMeta(it.Name, d.Potion, it.Meta)
	}
	if d.Banner > 0 {
		it.Tag = map[string]any{"Type": d.Banner}
	}
	if d.Map != "" {
		it = s.explorerMapItem(it, d.Map)
	}
	if d.Damage >= 0 {
		if most := s.maxDamage(it.Name); most > 0 {
			it = it.WithDamage(int32(math.Floor(float64((1 - d.Damage) * float32(most)))))
		}
	}
	if d.EnchantDraw {
		it = s.EnchantItem(it, d.EnchantLevel, d.EnchantBonus, d.Treasure)
	}
	for _, e := range d.Enchants {
		if id, ok := s.enchantByName(e.ID); ok {
			it = it.WithEnchant(id, int16(min(e.Level, math.MaxInt16))) //nolint:gosec // bounded
		}
	}
	per := max(int32(it.MaxStack(s.reg)), 1)
	var out []ItemStack
	for left := d.Count; left > 0; left -= per {
		part := it
		part.Count = uint8(min(left, per, 255)) //nolint:gosec // bounded
		out = append(out, part)
	}
	return out
}

// enchantByName finds an enchantment by its name, with or without the namespace.
func (s *Host) enchantByName(name string) (int16, bool) {
	name = identifier.Short(name)
	for _, e := range s.Enchantments() {
		if identifier.Short(e.Name) == name {
			return e.ID, true
		}
	}
	return 0, false
}

// lootTool is an item as match_tool sees it, nil for none.
func (s *Host) lootTool(it ItemStack) *loot.Tool {
	if it.Empty() {
		return nil
	}
	t := &loot.Tool{Name: it.Name, Count: int32(it.Count), Durability: s.maxDamage(it.Name) + 1 - it.Damage()}
	it.EachEnchant(func(id, lvl int16) {
		if e, ok := s.game.enchant(id); ok {
			t.Enchants = append(t.Enchants, loot.Enchant{ID: identifier.Short(e.Name), Level: int32(lvl)})
		}
	})
	t.HasTag = func(tag string) bool {
		info, ok := s.reg.Items.ByName(it.Name)
		return ok && slices.Contains(info.Tags, tag)
	}
	return t
}

// lootingOn is the Looting level of an item.
func (s *Host) lootingOn(it ItemStack) int32 {
	var n int32
	it.EachEnchant(func(id, lvl int16) {
		if e, ok := s.game.enchant(id); ok && e.Looting {
			n = max(n, int32(lvl))
		}
	})
	return n
}

// mobLoot reports the doMobLoot game rule.
func (s *Host) mobLoot() bool { return s.rules().DoMobLoot }

// killer is the player who gets credit for the mob's death: the last player to hurt it,
// while that still counts (LastHitByPlayer).
func (m *Mob) killer() *Player {
	if m.lastPlayer == nil || m.lastPlayer.entity == nil || !m.m.LastHitByPlayer() {
		return nil
	}
	return m.lastPlayer
}

// flagPowered is the actor flag a charged creeper shows.
const flagPowered = 9

// headDrops are the heads BDS drops for a mob a charged creeper's blast kills: only these
// exact types (a husk or stray drops none).
var headDrops = map[string]string{
	entityname.Creeper:        blockname.CreeperHead,
	entityname.Zombie:         blockname.ZombieHead,
	entityname.Skeleton:       blockname.SkeletonSkull,
	entityname.WitherSkeleton: blockname.WitherSkeletonSkull,
	entityname.Piglin:         blockname.PiglinHead,
}

// headDropUp is how far above the mob's feet the head appears.
const headDropUp = 1

// dropHead drops the mob's head when a charged creeper's blast killed it, as BDS's mob death.
func (m *Mob) dropHead(r *world.Region, at mgl32.Vec3) {
	if b := m.blast; b == nil || b.Mob != entityname.Creeper || !b.MobPowered {
		return
	}
	if name, ok := headDrops[m.m.Type()]; ok {
		m.deathItem(r, ItemStack{Name: name, Count: 1}, at.Add(mgl32.Vec3{0, headDropUp, 0}))
	}
}

// killerMob is the mob that last hurt this one while that still counts, for killed_by_entity
// (a skeleton's arrow killing a creeper drops a music disc).
func (m *Mob) killerMob(r *world.Region) *mob.Mob {
	id, _ := m.m.LastHurtBy()
	if id == behavior.NoID {
		return nil
	}
	return m.s.Mob(r, id)
}

// leavesLoot is whether a mob of its age leaves equipment and loot, as BDS: a baby leaves
// none, unless it is a monster.
func (m *Mob) leavesLoot() bool { return !m.m.Baby() || m.m.Monster() }

// dropOnDeath drops the mob's equipment and loot as it dies. Runs: the mob's region.
func (m *Mob) dropOnDeath(r *world.Region) {
	if !m.s.mobLoot() || !m.leavesLoot() {
		return
	}
	killer := m.killer()
	at := m.entity.Position()
	gear := killer.killGearFrom(r)
	looting := m.s.lootingOn(gear.held)
	m.dropEquipment(r, at, killer != nil, looting)
	m.dropHead(r, at)
	table := m.m.LootTable()
	if table == "" || m.s.entityLoot == nil {
		return
	}
	c := m.lootContext()
	c.KillerPlayer = killer != nil
	// BDS counts what the killer holds as the mob dies and its luck attribute, wherever it is by now.
	c.Looting, c.Tool, c.Luck = looting, m.s.lootTool(gear.held), gear.luck
	if killer != nil {
		c.Killer = entityname.Player
		c.Damager = c.Killer
	} else if o := m.killerMob(r); o != nil {
		c.Killer = o.Type()
		// Whoever owns it need not be near, or even online.
		c.KillerPet = o.Owner() != behavior.NoID
		c.Damager = c.Killer
	}
	for _, d := range m.s.entityLoot.Roll(table, c, nil) {
		for _, it := range m.s.lootStacks(d) {
			m.deathItem(r, it, at.Add(mgl32.Vec3{0, lootDropBelow, 0}))
		}
	}
}

// dropEquipment matches BDS. byPlayer is whether a player killed the mob, with that much Looting.
func (m *Mob) dropEquipment(r *world.Region, at mgl32.Vec3, byPlayer bool, looting int32) {
	rnd := lootRandom{m.m.Rand()}
	bonus := float32(looting) * lootingDropBonus
	for slot := range m.items.stacks {
		it := m.items.stacks[slot]
		if it.Empty() {
			continue
		}
		chance, picked := m.items.drop[slot], m.items.picked[slot]
		if chance == 0 && !picked {
			continue
		}
		chance += bonus
		always := picked || chance >= 1
		if !picked && !((byPlayer || always) && rnd.Float() < chance) {
			continue
		}
		if most := m.s.maxDamage(it.Name); !always && most > 0 {
			keep := max(most-equipWearBase, 1)
			a := rnd.Intn(keep)
			b := rnd.Intn(a + 1)
			if d := most - b; d <= keep {
				keep = max(d, 1)
			}
			it = it.WithDamage(keep)
		}
		m.items.stacks[slot] = ItemStack{}
		m.m.SetEquipment(slot, behavior.Item{})
		m.deathItem(r, it, at)
	}
}

// spawnMobDrop throws an item out where a mob is, as BDS: the usual
// scatter and a 10 tick pick-up delay.
func (s *Host) spawnMobDrop(r *world.Region, it ItemStack, at mgl32.Vec3) {
	s.spawnItemFor(r, s.freshStack(it), at, mgl32.Vec3{dropDrift(r), dropUp, dropDrift(r)}, mobDropDelay, 0)
}

// dropExperience drops the mob's death experience when its death has run its course.
// None after a sculk catalyst took the death.
func (m *Mob) dropExperience(r *world.Region) {
	if m.sculkTaken {
		return
	}
	xp := m.deathXP
	if m.isDragon() && m.s.onDragonDeath != nil {
		// The dragon's death ends the fight whatever killed it; its experience is the
		// fight's, not its definition's.
		xp = m.s.onDragonDeath(m.entity.UniqueID())
		if m.s.mobLoot() {
			// The last fifth comes as it leaves; the rest came while it died (dragonDeathTick).
			if m.s.dragonXP != nil {
				xp = dragon.LastBurst(xp)
			}
			m.s.SpawnExperience(r, m.entity.Position(), xp)
		}
		return
	}
	if !m.deathXPSet {
		if !m.s.mobLoot() {
			return
		}
		xp = m.m.DeathExperience()
	}
	m.s.SpawnExperience(r, m.entity.Position(), xp)
}

// Shoot is ShooterComponent's shot, fired from the mob at its target as BDS aims at a
// target: from the shooter's eyes with the projectile's offset, toward the middle of the target's box, starting a
// block out toward it; with gravity the pitch is the lower of the two that reach it at
// that speed (45 degrees up when none does). power above 0 replaces the projectile's own.
// An arrow takes the shooter's aux_val (a stray's slowness arrow, a bogged's poison), a
// thrown potion takes it as its potion (a witch's). The mob is the
// arrow's owner (passed through until the arrow leaves its box, shown to clients) but not
// yet its attacker: no kill credit or death message. The shot's sound plays at the
// mob's weapon attach point, as BDS's shot.
func (m *Mob) Shoot(_ *mob.Mob, target behavior.ID, def string, aux int32, power float32, sound int) {
	r := m.entity.Region()
	if r == nil || m.gone {
		return
	}
	group := ""
	if def == nameArrow {
		group = m.arrowGroup()
	}
	spec, ok := m.s.projectileSpec(def, group)
	if !ok {
		return
	}
	t := m.s.Actor(r, target)
	if t == nil {
		return
	}
	eyes := mglVec(m.firingPos())
	if spec.FromBody {
		eyes = mglVec(m.m.AttachPos(int(AttachBody)))
	}
	_, yaw, head, _ := m.m.Rotation()
	from := spec.Start(eyes, world.Rotation{Yaw: yaw, HeadYaw: head})
	tp, box := t.Pos(), t.Box()
	dx, dz := tp.X-from[0], tp.Z-from[2]
	dy := (box.Min.Y+box.Max.Y)/2 - from[1]
	h := float32(math.Sqrt(float64(dx*dx + dz*dz)))
	if h < 1e-7 {
		return
	}
	speed := power
	if speed <= 0 {
		speed = spec.Power
	}
	start := mgl32.Vec3{from[0] + dx/h, from[1], from[2] + dz/h}
	dir := mgl32.Vec3{dx, dy, dz}.Normalize()
	if g := spec.Gravity; g != 0 {
		v2 := float64(speed * speed)
		gh := float64(g * h)
		disc := v2*v2 - float64(g)*(2*float64(dy)*v2+gh*float64(h))
		pitch := -45.0
		if disc >= 0 {
			sq := math.Sqrt(disc)
			pitch = -degrees(math.Min(math.Atan2(v2-sq, gh), math.Atan2(v2+sq, gh)))
		}
		dir = world.LookVector(bearing(float64(dx), float64(dz)), float32(pitch))
	}
	pr := m.s.newProjectile(spec, start, dir, speed, nil)
	pr.shooter, pr.fromMob = m, true
	if def == nameArrow {
		m.enchantArrow(pr)
	}
	if def == nameArrow && aux > 0 && aux <= math.MaxUint8 {
		pr.aux = uint8(aux)
	}
	if pr.isPotion() && aux >= 0 && aux <= math.MaxInt16 {
		pr.potion = int16(aux)
	}
	if def == entityname.ThrownTrident {
		// A mob's trident carries no item; BDS's pickup item is then a plain
		// trident, and it stops when it hurts, as a player's does.
		pr.carryTrident(ItemStack{Name: itemname.Trident})
	}
	if !pr.launch(r) {
		return
	}
	if sound != behavior.NoSound {
		m.Sound(m.m, mob.SoundName(sound), m.m.AttachPos(int(AttachWeapon)))
	}
}

// enchantArrow gives an arrow the mob shoots the enchantments of the bow or crossbow in its
// main hand, as BDS's shot does for any mob: Power, Punch, Flame (5 seconds of fire) and
// Piercing. Multishot and Quick Charge do nothing for a mob.
func (m *Mob) enchantArrow(t *Projectile) {
	held := m.items.stacks[mob.EquipMainhand]
	if held.Empty() {
		return
	}
	t.power = heldEnchant(held, item.EnchantPower)
	t.punch = float32(heldEnchant(held, item.EnchantPunch)) * punchPerLevel
	if heldEnchant(held, item.EnchantFlame) > 0 {
		t.setFlame()
	}
	t.pierce = heldEnchant(held, item.EnchantPiercing)
}

// Explode is minecraft:explode going off, matching BDS, with the mob as the source, so it is not hurt and distances
// are measured from it. Damage is an entity explosion; the creeper is not credited as the attacker yet
// (Explosion has players only). An empty particle or sound effect keeps the default.
func (m *Mob) Explode(_ *mob.Mob, at behavior.Vec3, e state.Explosion) {
	r := m.entity.Region()
	if r == nil || m.gone {
		return
	}
	x := NewExplosion(mglVec(at), e.Power)
	x.Source, x.Cause = m.entity, DamageEntityExplosion
	x.Kind = m.class().explosion
	x.Fire, x.BreaksBlocks = e.Fire, e.Breaks
	x.AllowUnderwater, x.MaxResistance = e.AllowUnderwater, e.MaxResistance
	x.DamageScale, x.KnockbackScale = e.DamageScaling, e.KnockbackScaling
	x.ToggleBlocks, x.NegatesFallDamage, x.launches = e.TogglesBlocks, e.NegatesFallDamage, true
	if e.SoundEffect != "" {
		x.Sound = e.SoundEffect
	}
	m.s.Explode(r, x)
}
