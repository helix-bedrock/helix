package container

import (
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/world/nbtkey"
)

// Anvils, from BDS 1.26.60: what they make of two items and a name, and how they wear.

// The slots of an anvil among a player's UI slots.
const (
	// AnvilFirst holds the item worked on.
	AnvilFirst = 1
	// AnvilSecond holds what is used on it.
	AnvilSecond = 2
)

// Vanilla's numbers of an anvil, which a server may change ([AnvilNumbers]).
const (
	// AnvilTooExpensive is the cost a player out of creative is refused at.
	AnvilTooExpensive = 40
	// AnvilNameOnly is the most a rename alone costs.
	AnvilNameOnly = 39
	// AnvilStackCost is what merging enchantments onto a stack costs, whatever they are.
	AnvilStackCost = 40
	// AnvilMergeBonus is the percent of durability a plain merge of two items gives on top.
	AnvilMergeBonus = 12
	// AnvilRepairableBonus is the same for a merge through the repairable component.
	AnvilRepairableBonus = 7
	// AnvilMaterialShare is the part of the durability one material restores: a quarter.
	AnvilMaterialShare = 4
	// AnvilMergeCost is what a merge that repairs costs.
	AnvilMergeCost = 2
	// AnvilWearChance is the chance a use out of creative wears the anvil a step.
	AnvilWearChance = 0.12
	// AnvilNameLength is the most characters a name may have, from the text box's
	// max_length in bedrock-samples' anvil_screen.json. BDS's anvil code has no limit, but
	// the name is the client's text kept on the item, so longer ones are refused: the
	// lead's decision, and the game's own screen can never send one.
	AnvilNameLength = 30
)

// itemGlowStick, an item of Education Edition, is never merged with another.
const itemGlowStick = identifier.Prefix + "glow_stick"

// AnvilNumbers are the numbers of an anvil a server may change. Each is explained at the
// constant with vanilla's value.
type AnvilNumbers struct {
	// TooExpensive is [AnvilTooExpensive] unless changed, in levels.
	TooExpensive int32
	// NameLimit is [AnvilNameOnly] unless changed, in levels.
	NameLimit int32
	// StackCost is [AnvilStackCost] unless changed, in levels.
	StackCost int32
	// MergeBonus is [AnvilMergeBonus] unless changed, in percent.
	MergeBonus int32
	// RepairableBonus is [AnvilRepairableBonus] unless changed, in percent.
	RepairableBonus int32
	// MaterialShare is [AnvilMaterialShare] unless changed; below 1 counts as 1.
	MaterialShare int32
	// MergeCost is [AnvilMergeCost] unless changed, in levels.
	MergeCost int32
}

// AnvilUse is what a player puts in an anvil.
type AnvilUse struct {
	// First is the item worked on, Second what is used on it, which may be empty.
	First, Second item.Stack
	// Name is the text in the name box.
	Name string
	// Creative makes it free, and never too expensive.
	Creative bool
}

// AnvilResult is what an anvil makes.
type AnvilResult struct {
	// Result is the item made; no item means nothing is made.
	Result item.Stack
	// Cost is the levels taken.
	Cost int32
	// SecondUsed is how many of the second slot's items go. The first slot is used whole.
	SecondUsed uint8
	// MinLevel is the level the player must have.
	MinLevel int32
	// TooExpensive refuses it however many levels the player has.
	TooExpensive bool
}

// anvil is one use of an anvil being worked out.
type anvil struct {
	// AnvilUse is what is in it.
	AnvilUse
	// rules are the server's rules for the items.
	rules ItemRules
	// numbers are the anvil's own.
	numbers AnvilNumbers
	// book says the second item is an enchanted book.
	book bool
}

// VanillaAnvil is BDS's anvil. Paths in its order: the repairable component, then a
// repair material, then two of one item or an enchanted book. After that a new name, the
// price of earlier work, and the player's level.
func VanillaAnvil(rules ItemRules, numbers AnvilNumbers, use AnvilUse) AnvilResult {
	first, second, name := use.First, use.Second, use.Name
	if first.Empty() {
		return AnvilResult{}
	}
	a := anvil{AnvilUse: use, rules: rules, numbers: numbers, book: second.Name == itemname.EnchantedBook && second.Tag[nbtkey.Ench] != nil}
	result := first
	prior := first.RepairCost() + second.RepairCost()
	var cost, used int32
	if !second.Empty() {
		if first.Name == itemname.FilledMap || first.Name == itemname.EmptyMap {
			return AnvilResult{}
		}
		var ok bool
		if result, cost, used, ok = a.combine(); !ok {
			return AnvilResult{}
		}
	}
	var renamed int32
	if cost > 0 || second.Empty() {
		switch old := first.CustomName(); {
		case name != "" && name != old:
			result = result.WithName(name)
			cost++
			renamed = 1
		case name == "" && old != "":
			result = result.WithName("")
			cost++
			renamed = 1
		}
	}
	if cost <= 0 {
		return AnvilResult{}
	}
	total := cost + prior
	nameOnly := renamed == cost && renamed != 0
	tooExpensive := false
	switch {
	case nameOnly:
		total = min(total, numbers.NameLimit)
	case total >= numbers.TooExpensive && !use.Creative:
		tooExpensive = true
	}
	price := max(result.RepairCost(), second.RepairCost())
	if !nameOnly {
		price = 2*price + 1
	}
	out := AnvilResult{Result: result.WithTag(nbtkey.RepairCost, price), Cost: total, SecondUsed: uint8(max(min(used, 255), 0)), MinLevel: total, TooExpensive: tooExpensive} //nolint:gosec // clamped
	if use.Creative {
		out.Cost, out.MinLevel = 0, 0
	}
	return out
}

// merge is BDS's merging of the second item's enchantments onto result: it returns the merged
// item and what that adds to the cost. A book's price counts half, and a stack pays one
// fixed price.
func (a *anvil) merge(result item.Stack) (item.Stack, int32) {
	if a.Second.Tag[nbtkey.Ench] == nil {
		return result, 0
	}
	merged := a.rules.AddEnchants(result, a.Second)
	cost := a.rules.EnchantWeight(merged, a.book) - a.rules.EnchantWeight(a.First, a.book)
	if cost > 0 && a.First.Count >= 2 {
		cost = a.numbers.StackCost
	}
	return merged, cost
}

// combine is the part of the anvil that uses the second slot. ok false refuses the
// pair.
func (a *anvil) combine() (result item.Stack, cost, used int32, ok bool) {
	first, second := a.First, a.Second
	result = first
	limit := a.rules.MaxDamage(result.Name)
	if rule := a.rules.RepairRule(first.Name, second); rule != nil {
		result, used = componentRepair(a.rules, result, rule, second)
		same := first.Name == second.Name
		cost = used
		if same {
			cost = used << 1
		}
		if same && limit > 0 {
			bonus := min(a.numbers.RepairableBonus*limit/100, result.Damage())
			if d := result.Damage(); d > bonus {
				result = result.WithDamage(d - bonus)
			}
			used = int32(result.Count)
		}
		merged, extra := a.merge(result)
		if extra > 0 {
			result = merged
			cost += extra
		}
		return result, cost, used, true
	}
	if result.Damageable(limit) && a.rules.RepairedBy(result.Name, second.Name) {
		share := max(a.numbers.MaterialShare, 1)
		step := func(damage int32) int32 { return min(limit/share, damage) }
		damage := result.Damage()
		if step(damage) <= 0 {
			return result, 0, 0, false
		}
		for s := step(damage); used < int32(second.Count) && s > 0; s = step(damage) {
			damage -= s
			used++
		}
		return result.WithDamage(damage), used, used, true
	}
	if !a.book && (result.Name != second.Name || second.Name == itemGlowStick || !result.Damageable(limit)) {
		return result, 0, 0, false
	}
	var repaired int32
	if !a.book && result.Damageable(limit) {
		damage := max(first.Damage()+second.Damage()-limit-a.numbers.MergeBonus*limit/100, 0)
		if damage < result.Damage() {
			result = result.WithDamage(damage)
			repaired = a.numbers.MergeCost
		}
	}
	merged, extra := a.merge(result)
	return merged, extra + repaired, int32(result.Count), true
}

// AnvilWorn is the block an anvil becomes a step further worn, "" for one that breaks. A
// deprecated anvil counts as a whole one. ok is false for a block that is no anvil.
func AnvilWorn(block string) (next string, ok bool) {
	switch block {
	case blockname.Anvil, blockname.DeprecatedAnvil:
		return blockname.ChippedAnvil, true
	case blockname.ChippedAnvil:
		return blockname.DamagedAnvil, true
	case blockname.DamagedAnvil:
		return "", true
	}
	return "", false
}

// ItemRules are the server's rules for items that the stations which repair and take
// enchantments off ask for. Runs: anywhere.
type ItemRules interface {
	// MaxDamage is the durability of the item called name, 0 for none.
	MaxDamage(name string) int32
	// RepairRule is the rule of the repairable component that takes other as a repair of the
	// item called name, nil for none.
	RepairRule(name string, other item.Stack) *item.RepairRule
	// RepairedBy reports whether an anvil repairs the item called name with a material.
	RepairedBy(name, material string) bool
	// AddEnchants puts the enchantments of from that fit on to.
	AddEnchants(to, from item.Stack) item.Stack
	// EnchantWeight is what an item's enchantments are worth on an anvil, less for a book.
	EnchantWeight(s item.Stack, book bool) int32
	// OnlyCurses takes every enchantment off s and puts the curses of inputs on it. It says how
	// many curses they had.
	OnlyCurses(s item.Stack, inputs ...item.Stack) (cursed item.Stack, curses int)
	// EnchantRefund is what a grindstone pays back for an item's enchantments, in experience.
	EnchantRefund(s item.Stack) int32
}

// repairAmount is the amount a rule restores to the item called name, by BDS's two expressions.
func repairAmount(rules ItemRules, rule *item.RepairRule, name string, other item.Stack) int32 {
	switch rule.Amount {
	case item.RepairAmountOther:
		return rules.MaxDamage(other.Name) - other.Damage()
	case item.RepairAmountQuarter:
		return rules.MaxDamage(name) / AnvilMaterialShare
	}
	return 0
}

// componentRepair is BDS's repair through the component: damage falls by the amount, up
// to the damage left, once per item of other. It reports how many of other went.
func componentRepair(rules ItemRules, it item.Stack, rule *item.RepairRule, other item.Stack) (item.Stack, int32) {
	amount, damage := repairAmount(rules, rule, it.Name, other), it.Damage()
	var used int32
	for step := min(amount, damage); step > 0 && used < int32(other.Count); step = min(amount, damage) {
		damage -= step
		used++
	}
	return it.WithDamage(damage), used
}

// RepairPair is two items as one through the repairable component: each is repaired with the
// other and the less damaged one is kept with all its data. ok is false when the first has no
// rule that takes the second.
func RepairPair(rules ItemRules, first, second item.Stack) (repaired item.Stack, ok bool) {
	rule := rules.RepairRule(first.Name, second)
	if rule == nil {
		return item.Stack{}, false
	}
	a, _ := componentRepair(rules, first, rule, second)
	b, _ := componentRepair(rules, second, rule, first)
	if a.Damage() > b.Damage() {
		return b, true
	}
	return a, true
}
