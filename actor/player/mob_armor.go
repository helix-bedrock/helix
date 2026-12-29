package player

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/mob/wolf"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// mobArmourSlots are the slots a mob wears armour in: head to feet, then the body slot
// (horse and wolf armour).
var mobArmourSlots = [...]int{mob.EquipHead, mob.EquipChest, mob.EquipLegs, mob.EquipFeet, mob.EquipBody}

// TakesWhole is a wolf's armour taking the hit (armourTakes), which still landed.
func (m *Mob) TakesWhole(_ *mob.Mob, v float32, cause int) bool {
	return m.armourTakes(v, DamageCause(cause))
}

// Reduced is what a mob's armour leaves of damage v of cause: BDS takes the same steps for every mob as for
// players: a helmet against falling blocks, the armour share from the worn pieces' protection and toughness,
// then the protection enchantments, and Resistance last.
func (m *Mob) Reduced(_ *mob.Mob, v float32, cause int, by behavior.ID) float32 {
	c := DamageCause(cause)
	if !armorBypassed(c) {
		v = m.armourShare(v, c)
	}
	if m.class().witchArmour {
		v = m.witchReduction(v, c, by)
	} else if c != causeEnchantsSkip {
		v = m.protectionShare(v, c)
	}
	return m.effectResist(v, c)
}

// Took wears the pieces by the damage before armour, however much of it counted, and has the absorption attribute
// take its share of left.
func (m *Mob) Took(_ *mob.Mob, v, left float32, cause int) (dealt, absorbed float32) {
	c := DamageCause(cause)
	if !armorBypassed(c) {
		m.wearArmour(v, c)
	}
	return m.absorb(left, c)
}

// The armour points zombies and evokers have of their own, and the most worn armour adds to such
// points.
const (
	bareArmor   = 2
	ownArmorCap = 18
)

// armourShare takes the helmet and the worn armour points off v.
func (m *Mob) armourShare(v float32, c DamageCause) float32 {
	a := &m.items.stacks
	if !a[mob.EquipHead].Empty() && c >= 0 && c < causeFallingLimit && causesFallingHit>>c&1 != 0 {
		v *= helmetFalling
	}
	var points, tough float32
	for _, slot := range mobArmourSlots {
		if s := a[slot]; !s.Empty() {
			if p, ok := m.s.game.combat.armor[s.Name]; ok {
				points += float32(p.Protection)
				tough += float32(p.Toughness)
			}
		}
	}
	if own := m.class().ownArmor; own > 0 {
		points = min(points, ownArmorCap) + own
	}
	if a, ok := m.m.ShulkerArmor(); ok {
		// A shulker's shell is its armour, whatever it wears.
		points, tough = a, 0
	}
	return v * (1 - item.ArmorShare(points, tough, v, item.ArmorMaxShare))
}

// protectionShare takes the worn protection enchantments off v.
func (m *Mob) protectionShare(v float32, c DamageCause) float32 {
	var points float32
	for _, slot := range mobArmourSlots {
		s := m.items.stacks[slot]
		if s.Empty() {
			continue
		}
		s.EachEnchant(func(id, level int16) {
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
		if _, absorbs := g.combat.absorbs[s.Name]; absorbs || s.Empty() || fire && g.fireResistant[s.Name] {
			continue // armour that takes hits whole wears by those alone
		}
		if _, b := g.wearStack(s, n, rolls{m.s.Rand()}); b {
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
		s.EachEnchant(func(id, level int16) {
			e, ok := g.enchant(id)
			if !ok || e.AfterHurt == nil {
				return
			}
			if wear := e.AfterHurt(m, attacker, level); wear > 0 {
				g.wearStack(s, wear, rolls{m.s.Rand()})
				worn = true
			}
		})
	}
	if worn && m.entity != nil {
		m.entity.Send(m.armourPacket())
	}
}

// DepthStrider is the Depth Strider level of the boots the mob wears, which speeds it in
// water as a player's does.
func (m *Mob) DepthStrider(*mob.Mob) int32 {
	return heldEnchant(m.items.stacks[mob.EquipFeet], item.EnchantDepthStrider)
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

// armourTakes lets the mob's armour take a hit of v whole: it wears by the damage, rounded up,
// whatever is left of it, and no enchantment spares it. It reports false when nothing the mob
// wears takes damage of that cause. Those who see the mob are sent the worn piece by syncAttrs.
func (m *Mob) armourTakes(v float32, c DamageCause) bool {
	g := m.s.game
	if g == nil || v <= 0 {
		return false
	}
	for _, slot := range mobArmourSlots {
		s := &m.items.stacks[slot]
		a, ok := g.combat.absorbs[s.Name]
		if s.Empty() || !ok || !a.Takes(int(c)) {
			continue
		}
		left, wear := g.durabilityLeft(*s), int32(math.Ceil(float64(v)))
		_, broke := g.applyWear(s, wear)
		m.showWear(a, a.Cracked(left, left-wear), broke)
		return true
	}
	return false
}

// durabilityLeft is how much damage s takes before it breaks.
func (g *gameplay) durabilityLeft(s item.Stack) int32 {
	return int32(g.durability[s.Name].MaxDamage) - s.Damage() //nolint:gosec // max damage is small
}

// showWear shows and plays armour that cracked or broke on the mob.
func (m *Mob) showWear(a wolf.Armour, cracked, broke bool) {
	if m.entity == nil || m.entity.Region() == nil {
		return
	}
	if cracked {
		at := m.m.BodyCentre()
		m.s.ParticleType(m.entity.Region(), a.CrackParticle, at)
		playSound(m.entity.Region(), world.BlockAt(mglVec(at)), soundEvent{name: a.CrackSound, pos: mglVec(at), extra: -1}, nil)
	}
	if broke {
		at := m.entity.Position()
		playSound(m.entity.Region(), world.BlockAt(at), soundEvent{name: a.BreakSound, pos: at, extra: -1}, nil)
	}
}
