package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// The attribute modifiers worn armour gives, matching BDS 1.26.70 (helix-memory research
// note attributes-modifiers-1.26.70, sections 6.3 and 6.4), for players and mobs alike:
//   - Soul Speed boots: a movement modifier while the wearer moves on soul sand or soul soil,
//     and a 4% chance each such tick to wear the boots by one.
//   - Armour with knockback resistance (netherite): a knockback_resistance modifier per
//     piece, named "knockback_modifier_<slot>" with a UUID made from that name.

// EnchantSoulSpeed is the Soul Speed enchantment's ID.
const EnchantSoulSpeed int16 = 36

// soulSpeedID is BDS's UUID of the Soul Speed movement modifier.
var soulSpeedID = attribute.MustUUID("87F46A96-686F-4796-B035-22E16EE9E038")

// soulSpeedName is the Soul Speed modifier's name: BDS labels it as it labels sprinting.
const soulSpeedName = "Sprinting speed boost"

// Soul Speed's numbers.
const (
	// soulSpeedBase and soulSpeedPerLevel make the modifier's amount: base plus per level
	// times the level (add, on the value), BDS's (level*0.35+1)*0.03.
	soulSpeedBase     = 0.03
	soulSpeedPerLevel = 0.0105
	// soulSpeedWearChance is the chance a tick on a soul block wears the boots, by
	// soulSpeedWear durability.
	soulSpeedWearChance = 0.04
	soulSpeedWear       = 1
	// soulSpeedProbe is how far under the feet the block stood on is looked for: soul sand's
	// top is 1/8 under its block's, soul soil's at the block's top, so both are the block this
	// far under the feet. Helix's reading of "the block under the actor".
	soulSpeedProbe = 0.2
)

// isSoulGround reports whether name is soul sand or soul soil: Soul Speed works and a wither is
// built on both.
func isSoulGround(name string) bool {
	return name == blockname.SoulSand || name == blockname.SoulSoil
}

// soulSpeedLevel is the Soul Speed level of boots for an entity with its feet at feet: the
// enchantment's level while it stands on soul sand or soul soil, 0 elsewhere.
func (s *Host) soulSpeedLevel(r *world.Region, feet mgl32.Vec3, boots ItemStack) int16 {
	if boots.Empty() {
		return 0
	}
	b, ok := r.Block(world.BlockAt(feet.Sub(mgl32.Vec3{0, soulSpeedProbe, 0})), 0)
	if !ok {
		return 0
	}
	if !isSoulGround(s.reg.Blocks.Name(b)) {
		return 0
	}
	lvl, _ := firstEnchantLevel(boots, EnchantSoulSpeed)
	return max(lvl, 0)
}

// putSoulSpeed takes the Soul Speed modifier off a and puts it back for level, as BDS's
// check does each tick its wearer moves; it reports whether a's value changed.
func putSoulSpeed(a *attribute.Instance, level int16) bool {
	was := a.Value()
	if level <= 0 {
		a.RemoveModifier(soulSpeedID)
		return a.Value() != was
	}
	a.PutModifier(attribute.Modifier{
		ID: soulSpeedID, Name: soulSpeedName, Amount: soulSpeedBase + float32(level)*soulSpeedPerLevel,
		Operation: attribute.OperationAdd, Operand: attribute.OperandValue,
	})
	return a.Value() != was
}

// tickSoulSpeed is a player's Soul Speed check, each tick it moved: the movement modifier,
// sent when the speed changed, and the boots' wear (not in creative). Runs: the player's
// region, once a tick.
func (p *Player) tickSoulSpeed(r *world.Region, moved bool) {
	if !moved || p.spectating() {
		return
	}
	lvl := p.s.soulSpeedLevel(r, p.feet(), p.inventory.armor[armorFeet])
	if putSoulSpeed(&p.attributes[attrMovement], lvl) {
		p.send(&packet.UpdateAttributes{EntityRuntimeID: p.runtimeID, Attributes: []protocol.Attribute{p.attributes.entry(attrMovement)}, Tick: p.entity.Tick()})
	}
	if lvl > 0 && !p.creative() && p.rng.Float32() < soulSpeedWearChance {
		if p.hurtStack(&p.inventory.armor[armorFeet], soulSpeedWear) {
			p.sendArmour()
			p.showArmor()
		}
	}
}

// tickSoulSpeed is a mob's Soul Speed check, each tick it moved: the movement modifier on
// its movement attribute (sent by syncAttrs) and the boots' wear, which is shown only when
// they break. Runs: Apply.
func (m *Mob) tickSoulSpeed(r *world.Region, feet mgl32.Vec3, moved bool) {
	a := m.m.AttributeInstance(attrMovementName)
	if !moved || a == nil || m.s.game == nil {
		return
	}
	boots := &m.items.stacks[mob.EquipFeet]
	lvl := m.s.soulSpeedLevel(r, feet, *boots)
	putSoulSpeed(a, lvl)
	if lvl > 0 && m.m.Rand().NextFloat() < soulSpeedWearChance {
		if _, broke := m.s.game.wearStack(boots, soulSpeedWear, lootRandom{m.m.Rand()}); broke {
			m.m.SetEquipment(mob.EquipFeet, mobItem(*boots))
			m.entity.Send(m.armourPacket())
		}
	}
}

// armorKnockback is what an entity's armour has put on its knockback resistance: per armour
// slot (head to feet) the name of the piece last seen there and the modifier slot its
// modifier went on (1 + slot, 0 for none).
type armorKnockback struct {
	// names are the pieces last seen in each armour slot.
	names [4]string
	// slots are the modifier slots (1 + the piece's slot) of their modifiers, 0 for none.
	slots [4]int8
}

// knockbackSlotDefault is the slot BDS names the modifier by for a piece without a wearable
// slot.
const knockbackSlotDefault = 2

// knockbackModifierNames and knockbackModifierIDs are BDS's armour knockback modifier name
// ("knockback_modifier_" and the slot: 0 head, 1 chest, 2 legs, 3 feet) and its UUID, the
// name's MD5 name UUID, by slot.
var (
	knockbackModifierNames = [4]string{"knockback_modifier_0", "knockback_modifier_1", "knockback_modifier_2", "knockback_modifier_3"}
	knockbackModifierIDs   = [4]attribute.UUID{
		attribute.NameUUID(knockbackModifierNames[0]), attribute.NameUUID(knockbackModifierNames[1]),
		attribute.NameUUID(knockbackModifierNames[2]), attribute.NameUUID(knockbackModifierNames[3]),
	}
)

// armorKnockbackStep puts the knockback resistance of the armour worn (head to feet) on a, as
// BDS's equip-armour event does for any mob or player: when a slot's piece changed, the old
// piece's modifier comes off and the new piece's goes on when it has knockback resistance
// (helix-data's item_combat armour knockback). The modifier is saved with the attribute.
// Runs: owner of the entity, each tick; only a changed slot does any work.
func (s *Host) armorKnockbackStep(k *armorKnockback, a *attribute.Instance, worn []ItemStack) {
	g := s.game
	if g == nil || a == nil {
		return
	}
	for i := range min(len(worn), len(k.names)) {
		name := worn[i].Name
		if name == k.names[i] {
			continue
		}
		k.names[i] = name
		if k.slots[i] != 0 {
			a.RemoveModifier(knockbackModifierIDs[k.slots[i]-1])
			k.slots[i] = 0
		}
		v := g.combat.armor[name].Knockback
		if v <= 0 {
			continue
		}
		slot := knockbackSlotDefault
		if t, ok := s.reg.Items.ByName(name); ok && t.Wearable && int(t.ArmorSlot) < len(knockbackModifierIDs) {
			slot = int(t.ArmorSlot)
		}
		a.PutModifier(attribute.Modifier{
			ID: knockbackModifierIDs[slot], Name: knockbackModifierNames[slot], Amount: v,
			Operation: attribute.OperationAdd, Operand: attribute.OperandValue, Saved: true,
		})
		k.slots[i] = int8(slot + 1) //nolint:gosec // 1 to 4
	}
}
