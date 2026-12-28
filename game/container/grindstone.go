package container

import (
	"slices"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/world/nbtkey"
)

// Grindstones, from BDS 1.26.60: what they make of one or two items and what they pay back.

// The slots of a grindstone among a player's UI slots.
const (
	// GrindstoneFirst holds the upper item.
	GrindstoneFirst = 16
	// GrindstoneSecond holds the lower one.
	GrindstoneSecond = 17
)

const (
	// GrindstoneBonusShare is vanilla's part of the durability two merged items get on top of
	// their sum: a twentieth.
	GrindstoneBonusShare = 20
	// grindstoneMaxCurses is the most curses a result may keep, by which it is priced.
	grindstoneMaxCurses = 3
)

// grindstoneCurseCost is the result's price of later work by how many curses it kept.
var grindstoneCurseCost = [grindstoneMaxCurses + 1]int32{0, 1, 3}

// GrindstoneResult is what a grindstone makes.
type GrindstoneResult struct {
	// Result is the item made; no item means nothing is made.
	Result item.Stack
	// Experience is what the inputs pay back, before BDS's random share is added.
	Experience int32
}

// VanillaGrindstone is BDS's grindstone. Each slot takes one item. Two of one damageable
// item merge their durability; either way enchantments come off but curses, a book with
// none left goes back to a plain book, and a single item it would not change, or a
// trimmed item alone in the first slot, makes nothing. bonusShare is [GrindstoneBonusShare]
// unless a server changes it; below 1 counts as 1.
func VanillaGrindstone(rules ItemRules, bonusShare int32, first, second item.Stack) GrindstoneResult {
	if first.Count >= 2 || second.Count >= 2 || first.Empty() && second.Empty() {
		return GrindstoneResult{}
	}
	var result item.Stack
	if !first.Empty() && !second.Empty() {
		if first.Name != second.Name || !first.Damageable(rules.MaxDamage(first.Name)) || !second.Damageable(rules.MaxDamage(second.Name)) {
			return GrindstoneResult{}
		}
		var ok bool
		if result, _, ok = keepCurses(rules, grindstoneMerged(rules, bonusShare, first, second), first, second); !ok {
			return GrindstoneResult{}
		}
	} else {
		input := first
		if input.Empty() {
			input = second
		} else if first.Tag[item.TrimTag] != nil {
			return GrindstoneResult{}
		}
		var kept, ok bool
		if result, kept, ok = keepCurses(rules, input, input); !ok || !grindstoneChanges(input, result) {
			return GrindstoneResult{}
		}
		if result.Name == itemname.EnchantedBook && !kept {
			result.Name = itemname.Book
		}
	}
	return GrindstoneResult{Result: result, Experience: rules.EnchantRefund(first) + rules.EnchantRefund(second)}
}

// keepCurses takes every enchantment but the curses off result, keeps the curses of
// inputs, and prices it by how many. ok false means too many for BDS's price table.
func keepCurses(rules ItemRules, result item.Stack, inputs ...item.Stack) (out item.Stack, kept, ok bool) {
	out, curses := rules.OnlyCurses(result, inputs...)
	if curses > grindstoneMaxCurses {
		return result, true, false
	}
	return out.WithTag(nbtkey.RepairCost, grindstoneCurseCost[curses]), curses > 0, true
}

// grindstoneChanges reports whether a grindstone did anything to an item: its
// enchantments or price differ.
func grindstoneChanges(input, result item.Stack) bool {
	return input.RepairCost() != result.RepairCost() || !slices.Equal(input.Enchants(), result.Enchants())
}

// grindstoneMerged is two damaged items as one. Items with the repairable component work
// it out through their rule and keep the less damaged way; others add their durability
// and a twentieth, keeping the data of the first that has any.
func grindstoneMerged(rules ItemRules, bonusShare int32, first, second item.Stack) item.Stack {
	if repaired, ok := RepairPair(rules, first, second); ok {
		return repaired
	}
	base := first
	if base.Tag == nil {
		base = second
	}
	limit := rules.MaxDamage(first.Name)
	return base.WithDamage(max(first.Damage()+second.Damage()-limit-limit/max(bonusShare, 1), 0))
}
