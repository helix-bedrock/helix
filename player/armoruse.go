package player

import (
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
)

// ArmorEquipEvent fires before a player puts on the armour it holds by using it. Cancel
// leaves things as they are.
type ArmorEquipEvent struct {
	Cancellable
	Player *Player
	// Item is what goes on, Worn what comes off, empty if nothing.
	Item, Worn ItemStack
}

// OnArmorEquip listens to players putting armour on by using it.
func OnArmorEquip(s *Setup, fn func(e *ArmorEquipEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.armorEquipEv, fn, p, opts...)
}

// equipSounds are the sounds of putting on the armour of each material, as measured on BDS
// 1.26.70: a turtle shell sounds like leather.
var equipSounds = armourSounds([]armourSound{
	{packet.SoundEventEquipLeather, []string{itemname.LeatherHelmet, itemname.LeatherChestplate, itemname.LeatherLeggings, itemname.LeatherBoots, itemname.TurtleHelmet}},
	{packet.SoundEventEquipChain, []string{itemname.ChainmailHelmet, itemname.ChainmailChestplate, itemname.ChainmailLeggings, itemname.ChainmailBoots}},
	{packet.SoundEventEquipIron, []string{itemname.IronHelmet, itemname.IronChestplate, itemname.IronLeggings, itemname.IronBoots}},
	{packet.SoundEventEquipGold, []string{itemname.GoldenHelmet, itemname.GoldenChestplate, itemname.GoldenLeggings, itemname.GoldenBoots}},
	{packet.SoundEventEquipDiamond, []string{itemname.DiamondHelmet, itemname.DiamondChestplate, itemname.DiamondLeggings, itemname.DiamondBoots}},
	{packet.SoundEventEquipNetherite, []string{itemname.NetheriteHelmet, itemname.NetheriteChestplate, itemname.NetheriteLeggings, itemname.NetheriteBoots}},
	{packet.SoundEventEquipCopper, []string{itemname.CopperHelmet, itemname.CopperChestplate, itemname.CopperLeggings, itemname.CopperBoots}},
	{packet.SoundEventEquipElytra, []string{itemname.Elytra}},
})

// armourSound is one sound and the items that make it.
type armourSound struct {
	sound string
	items []string
}

// armourSounds turns the list of sounds into each item's sound.
func armourSounds(list []armourSound) map[string]string {
	m := map[string]string{}
	for _, l := range list {
		for _, item := range l.items {
			m[item] = l.sound
		}
	}
	return m
}

// equipSound is the sound of putting an item on: its material's, or the generic one for
// everything else that is worn, such as heads, a carved pumpkin and items of a plugin.
func equipSound(item string) string {
	if s, ok := equipSounds[item]; ok {
		return s
	}
	return packet.SoundEventEquipGeneric
}

// playEquipSound plays the sound of putting item on to every player near, the wearer too.
// Runs: the player's region.
func (p *Player) playEquipSound(item string) {
	if r := p.entity.Region(); r != nil {
		playSound(r, p.eyeBlock(), soundEvent{name: equipSound(item), pos: p.entity.Position(), extra: -1, entity: entityname.Player}, nil)
	}
}

// EquipArmorFunc puts on the armour the player holds; false if held is not armour, or
// may not go on.
type EquipArmorFunc func(p *Player, held ItemStack) bool

// vanillaEquipArmor is BDS's use of a piece of armour: what is worn in its slot swaps
// with what is held. Items locked in their slot do not move, and neither does a worn
// piece with the Curse of Binding outside creative, the rules of moving them by hand.
// Other wearable items, such as heads, are not used this way in BDS.
func vanillaEquipArmor(p *Player, held ItemStack) bool {
	g := p.s.game
	t, ok := p.s.reg.Items.ByName(held.Name)
	if _, armor := g.combat.armor[held.Name]; !ok || !armor || !t.Wearable || int(t.ArmorSlot) >= len(p.inventory.armor) {
		return false
	}
	inv := &p.inventory
	worn := inv.armor[t.ArmorSlot]
	if lock, _ := held.Tag[nbtkey.ItemLock].(uint8); lock == itemLockInSlot {
		return false
	}
	if !p.mayRemove(slotRef{kind: containerArmor, stack: &inv.armor[t.ArmorSlot]}, worn) {
		return false
	}
	if g.armorEquipEv.Has() {
		e := ArmorEquipEvent{Player: p, Item: held, Worn: worn}
		g.armorEquipEv.fire(&e)
		if e.Cancelled() {
			return false
		}
	}
	inv.armor[t.ArmorSlot], inv.main[inv.held] = held, worn
	p.playEquipSound(held.Name)
	p.sendArmour()
	p.sendHeld()
	p.sendEquipment()
	p.flush()
	return true
}
