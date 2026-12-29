package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
)

const (
	// armorHead is the helmet's armour slot.
	armorHead = 0
)

// equipHeight is how far above the feet armour put in an armour slot sounds, as measured on
// BDS 1.26.70: a helmet at the head, a chestplate and leggings at half the wearer's height,
// boots at the feet, a shield (its slot is no armour slot) at half the height.
func equipHeight(slot int, head, height float32) float32 {
	switch slot {
	case armorHead:
		return head
	case armorFeet:
		return 0
	}
	return height / 2
}

// equipHeard reports whether putting on now where was was makes a sound: something that is
// worn, a shield too, and not what was there already. Taking armour off is silent.
func (s *Host) equipHeard(was, now ItemStack) bool {
	if now.Empty() || was.Same(now) {
		return false
	}
	t, ok := s.reg.Items.ByName(now.Name)
	return ok && (t.Wearable || now.Name == itemname.Shield)
}

// playEquipSound plays the sound of what the player now wears in an armour slot to every
// player near, the wearer too, when it is not what was there. Runs: the player's region.
func (p *Player) playEquipSound(slot int, was ItemStack) {
	if slot >= humanoidArmourSlots || p.entity == nil {
		return
	}
	r, now := p.entity.Region(), p.inventory.armor[slot]
	if r == nil || !p.s.equipHeard(was, now) {
		return
	}
	_, height := p.bodySize()
	at := p.feet().Add(mgl32.Vec3{0, equipHeight(slot, p.headHeight(), height), 0})
	playSound(r, p.eyeBlock(), soundEvent{name: equipSound(now.Name), pos: at, extra: -1, entity: entityname.Player, actor: p.entity.UniqueID()}, nil)
}

// playEquipSound plays the sound of what the mob now wears in an equipment slot, when it is
// armour, or a shield in its other hand, and not what was there. Runs: r's owner.
func (m *Mob) playEquipSound(r *world.Region, slot int, was ItemStack) {
	armour := slot - mob.EquipHead
	if armour < 0 && slot != mob.EquipOffhand || armour >= humanoidArmourSlots || r == nil || m.entity == nil {
		return
	}
	now := m.items.stacks[slot]
	if !m.s.equipHeard(was, now) {
		return
	}
	at, b := mglVec(m.m.BodyCentre()), m.m.Box()
	height := b.Max.Y - b.Min.Y
	at[1] = b.Min.Y + equipHeight(armour, m.m.Head().Y-b.Min.Y, height)
	playSound(r, world.BlockAt(at), soundEvent{name: equipSound(now.Name), pos: at, extra: -1, entity: m.m.Type(), actor: m.entity.UniqueID(), baby: m.m.Baby()}, nil)
}

// wearItem puts a stack in an equipment slot of a mob in the world, with its equip sound.
// Runs: the mob's region.
func (m *Mob) wearItem(slot int, it ItemStack) {
	if slot < 0 || slot >= mob.EquipSlots {
		return
	}
	was := m.items.stacks[slot]
	m.setItem(slot, it)
	if m.entity != nil {
		m.playEquipSound(m.entity.Region(), slot, was)
	}
}
