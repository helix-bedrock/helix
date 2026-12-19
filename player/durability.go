package player

import (
	"maps"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/nbtkey"
)

// EnchantUnbreaking is BDS's Unbreaking enchantment ID.
const EnchantUnbreaking int16 = 17

// Durability rules BDS 1.26.60 wears held items by when they break a block
// (helix-data's break_place table of items.json).
const (
	wearWeapon = "weapon"
	wearDigger = "digger"
	wearShears = "shears"
)

// WearFunc returns how much damage the held item takes for breaking b.
type WearFunc func(b *BreakInfo) int32

// unbreakingChance is BDS's default damage chance: 100 / (level+1)
// percent.
func unbreakingChance(level int16) int32 { return 100 / (int32(level) + 1) }

// wear is BDS's rule for the held item breaking a block: weapons take 2
// and diggers 1 on a block with a destroy time above 0, shears 1 on any
// block.
func (g *gameplay) wear(b *BreakInfo) int32 {
	d, ok := g.durability[b.Item.Name]
	if !ok {
		return 0
	}
	switch d.Rule {
	case wearWeapon:
		if b.DestroyTime > 0 {
			return 2
		}
	case wearDigger:
		if b.DestroyTime > 0 {
			return 1
		}
	case wearShears:
		return 1
	}
	return 0
}

// itemDamage is the damage saved in an item's tag (BDS's int "Damage").
func itemDamage(s ItemStack) int32 {
	d, _ := s.Tag[nbtkey.Damage].(int32)
	return d
}

// hurtHeld damages the held item by n as BDS's hurtAndBreak does: nothing
// for an unbreakable item, each enchantment's DamageChance may skip it, and
// past its max damage the item breaks with the break sound.
func (p *Player) hurtHeld(n int32) {
	inv := &p.inventory
	if p.hurtStack(&inv.main[inv.held], n) {
		p.sendHeld()
		p.flush()
	}
}

// hurtStack damages a stack by n; true if it changed, for the caller to tell the
// client.
func (p *Player) hurtStack(s *ItemStack, n int32) bool {
	changed, broke := p.wearStack(s, n)
	if broke {
		if r := p.entity.Region(); r != nil {
			playSound(r, p.eyeBlock(), soundEvent{name: packet.SoundEventBreak, pos: p.entity.Position(), extra: -1}, nil)
		}
	}
	return changed
}

// wearStack damages a stack by n, without a sound; it reports whether the stack
// changed, for the caller to tell the client, and whether an item broke. The
// ItemDamageEvent fires after Unbreaking's rolls, the ItemBreakEvent once it broke.
func (p *Player) wearStack(s *ItemStack, n int32) (changed, broke bool) {
	g := p.s.game
	if !g.itemDamageEv.Has() && !g.itemBreakEv.Has() {
		return g.wearStack(s, n, p.rng)
	}
	if n = g.wearDamage(*s, n, p.rng); n <= 0 {
		return false, false
	}
	if g.itemDamageEv.Has() {
		e := ItemDamageEvent{Player: p, Item: *s, Damage: n}
		g.itemDamageEv.fire(&e)
		if e.Cancelled() || e.Damage <= 0 {
			return false, false
		}
		n = e.Damage
	}
	before := *s
	before.Tag = maps.Clone(s.Tag)
	changed, broke = g.applyWear(s, n)
	if broke && g.itemBreakEv.Has() {
		g.itemBreakEv.fire(&ItemBreakEvent{Player: p, Item: before})
	}
	return changed, broke
}

// wearRoll is the random a wear's Unbreaking roll draws from.
type wearRoll interface{ Int32N(n int32) int32 }

// wearStack matches BDS for anyone's item: none for
// items without durability or marked Unbreakable, each enchantment's DamageChance may skip
// it, past the most damage the item breaks (one of the stack goes).
func (g *gameplay) wearStack(s *ItemStack, n int32, rng wearRoll) (changed, broke bool) {
	return g.applyWear(s, g.wearDamage(*s, n, rng))
}

// wearDamage is the damage a wear of n does to s: none for an item without durability or
// marked Unbreakable, or when an enchantment's DamageChance skips it.
func (g *gameplay) wearDamage(s ItemStack, n int32, rng wearRoll) int32 {
	if n <= 0 {
		return 0
	}
	d, ok := g.durability[s.Name]
	if s.Empty() || !ok || d.MaxDamage <= 0 {
		return 0
	}
	if u, _ := s.Tag[nbtkey.Unbreakable].(uint8); u != 0 {
		return 0
	}
	skip := false
	enchantLevels(s, func(id, lvl int16) {
		if e, ok := g.enchant(id); ok && e.DamageChance != nil && lvl > 0 && rng.Int32N(100) >= e.DamageChance(lvl) {
			skip = true
		}
	})
	if skip {
		return 0
	}
	return n
}

// applyWear puts n damage on s: past its most damage the item breaks (one of the stack goes).
func (g *gameplay) applyWear(s *ItemStack, n int32) (changed, broke bool) {
	d, ok := g.durability[s.Name]
	if n <= 0 || s.Empty() || !ok {
		return false, false
	}
	damage := itemDamage(*s) + n
	// A fresh map, not the stack's: a copied ItemStack shares its tag map, and the copy
	// (a kit, an event's item, the stack a plugin gave out) must not wear with it.
	tag := make(map[string]any, len(s.Tag)+1)
	maps.Copy(tag, s.Tag)
	tag[nbtkey.Damage] = damage
	s.Tag = tag
	if damage > int32(d.MaxDamage) { //nolint:gosec // max damage is small
		broke = true
		s.Count--
		if s.Count == 0 {
			*s = ItemStack{}
		} else {
			delete(s.Tag, nbtkey.Damage)
		}
	}
	return true, broke
}

// durabilityTable indexes helix-data's durability by item name.
func durabilityTable(b *data.BreakPlace) map[string]data.Durability { return b.Items }

// Damage is the damage an item has taken, 0 when new.
func (s ItemStack) Damage() int32 { return itemDamage(s) }

// MaxDamage is the most damage an item can take before it breaks, 0 for an item without
// durability.
func (p *Player) MaxDamage(name string) int32 { return p.maxDamage(name) }

// SetHeldDamage sets the damage of the item in the player's hand, from 0 to its most, and
// shows it at once. Nothing rolls for Unbreaking and nothing breaks. It reports false
// for an item that cannot be damaged (none, no durability, or marked unbreakable). Runs:
// the player's region.
func (p *Player) SetHeldDamage(damage int32) bool {
	inv := &p.inventory
	held := &inv.main[inv.held]
	if !p.damageable(*held) {
		return false
	}
	*held = withDamage(*held, min(max(damage, 0), p.maxDamage(held.Name)))
	p.sendHeld()
	p.flush()
	return true
}
