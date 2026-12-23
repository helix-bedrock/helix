package player

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// mobArmourSlots are the slots a mob wears armour in: head to feet, then the body slot
// (horse and wolf armour).
var mobArmourSlots = [...]int{mob.EquipHead, mob.EquipChest, mob.EquipLegs, mob.EquipFeet, mob.EquipBody}

// AfterArmor is what a mob's armour leaves of damage v of cause: BDS 1.26.60's Mob hurt
// takes the same steps for every mob as for players: a helmet against falling blocks, the
// armour share from the worn pieces'
// protection and toughness, then the protection enchantments. The worn pieces
// wear by the damage before armour, as the health change's BDS does.
// Resistance and the absorption attribute come last, as the health delegate
// takes them.
func (m *Mob) AfterArmor(_ *mob.Mob, v float32, cause int, by behavior.ID) float32 {
	c := DamageCause(cause)
	if !armorBypassed(c) {
		raw := v
		v = m.armourShare(v, c)
		m.wearArmour(raw, c)
	}
	if m.m.Type() == entityname.Witch {
		v = m.witchReduction(v, c, by)
	} else if c != causeEnchantsSkip {
		v = m.protectionShare(v, c)
	}
	return m.absorb(m.effectResist(v, c), c)
}

// An evoker's own armour points, and the most its worn armour adds to them.
const (
	evokerArmor    = 2
	evokerArmorCap = 18
)

// armourShare takes the helmet and the worn armour points off v.
func (m *Mob) armourShare(v float32, c DamageCause) float32 {
	a := &m.items.stacks
	if !a[mob.EquipHead].Empty() && c >= 0 && c < causeFallingLimit && causesFallingHit>>c&1 != 0 {
		v *= helmetFalling
	}
	var armor, tough float32
	for _, slot := range mobArmourSlots {
		if s := a[slot]; !s.Empty() {
			if p, ok := m.s.game.combat.armor[s.Name]; ok {
				armor += float32(p.Protection)
				tough += float32(p.Toughness)
			}
		}
	}
	if m.m.Type() == entityname.EvocationIllager {
		armor = min(armor, evokerArmorCap) + evokerArmor
	}
	if a, ok := m.m.ShulkerArmor(); ok {
		// A shulker's shell is its armour, whatever it wears.
		armor, tough = a, 0
	}
	if armor <= 0 {
		return v
	}
	x := armor - v/(tough*toughnessShare+toughnessBase)
	share := float32(armorMaxShare)
	if x <= armorFullPoints {
		share = max(x, armor*armorMinShare) / armorPerPoint
	}
	return v * (1 - share)
}

// protectionShare takes the worn protection enchantments off v.
func (m *Mob) protectionShare(v float32, c DamageCause) float32 {
	var points float32
	for _, slot := range mobArmourSlots {
		s := m.items.stacks[slot]
		if s.Empty() {
			continue
		}
		enchantLevels(s, func(id, level int16) {
			if e, ok := m.s.game.enchant(id); ok && e.Protection != nil && points < maxProtectionCount {
				points += float32(e.Protection(level, c))
			}
		})
	}
	counted := max(min(points, protectionLimit), 0)
	return v * (1 - counted*protectionPoint)
}

// wearArmour matches BDS over every armour slot: each worn piece
// takes a quarter of the damage, at least one, by the item's own hurtAndBreak (Unbreaking,
// Unbreakable); fire spares fire resistant pieces. A broken piece plays its break sound at
// the mob and those who see the mob are sent its armour again; wear alone sends nothing,
// as BDS's Mob sends nothing for it (only players are told their armour's damage).
func (m *Mob) wearArmour(damage float32, c DamageCause) {
	g := m.s.game
	if g == nil {
		return
	}
	n := max(int32(damage)/armorWearShare, armorWearMin)
	fire := c >= 0 && c < causeFireLimit && causesFire>>c&1 != 0
	broke := false
	for _, slot := range mobArmourSlots {
		s := &m.items.stacks[slot]
		if s.Empty() || fire && g.fireResistant[s.Name] {
			continue
		}
		if _, b := g.wearStack(s, n, lootRandom{}); b {
			broke = true
		}
	}
	if !broke || m.entity == nil {
		return
	}
	if r := m.entity.Region(); r != nil {
		at := m.entity.Position()
		playSound(r, world.BlockAt(at), soundEvent{name: packet.SoundEventBreak, pos: at, extra: -1, entity: m.m.Type(), actor: m.entity.UniqueID()}, nil)
	}
	m.entity.Send(m.armourPacket())
}

// thornsHurt runs the after-hurt enchantments (Thorns) of each armour piece the mob wears
// on whoever hit it, as a player's do: for a melee hit or a projectile, a player or a mob
// attacker, the piece taking the wear the enchantment asks for.
func (m *Mob) thornsHurt(r *world.Region, by behavior.ID, cause DamageCause) {
	g := m.s.game
	if g == nil || cause != DamageEntityAttack && cause != causeProjectile {
		return
	}
	attacker, ok := m.s.entityByID(r, by).(Living)
	if !ok || attacker == Living(m) {
		return
	}
	worn := false
	for _, slot := range mobArmourSlots {
		s := &m.items.stacks[slot]
		if s.Empty() {
			continue
		}
		enchantLevels(*s, func(id, level int16) {
			e, ok := g.enchant(id)
			if !ok || e.AfterHurt == nil {
				return
			}
			if wear := e.AfterHurt(m, attacker, level); wear > 0 {
				g.wearStack(s, wear, lootRandom{})
				worn = true
			}
		})
	}
	if worn && m.entity != nil {
		m.entity.Send(m.armourPacket())
	}
}

// enchantDepthStrider is Depth Strider's enchantment ID.
const enchantDepthStrider = int16(7)

// DepthStrider is the Depth Strider level of the boots the mob wears, which speeds it in
// water as a player's does.
func (m *Mob) DepthStrider(*mob.Mob) int32 {
	return heldEnchant(m.items.stacks[mob.EquipFeet], enchantDepthStrider)
}

// witchMagicShare is the part of magic damage a witch takes.
const witchMagicShare = 0.15

// witchReduction is the witch's step in place of the protection enchantments, matching
// BDS: damage from itself does nothing (self-destruct aside), magic is cut to
// witchMagicShare after Resistance, and the rest passes untouched.
func (m *Mob) witchReduction(v float32, c DamageCause, by behavior.ID) float32 {
	if by == m.m.ID() && c != DamageSelfDestruct {
		return 0
	}
	if c != DamageMagic {
		return v
	}
	if amp, ok := m.m.EffectAmplifier(int(EffectResistance)); ok && resisted(c) {
		v = resistanceDamage(amp, v)
	}
	return v * witchMagicShare
}
