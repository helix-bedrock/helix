package container_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/world/nbtkey"
)

const (
	// toolDamage is the durability of everything a bench knows.
	toolDamage = 100
	// sharp and cursed are the enchantments a bench knows: a plain one and a curse.
	sharp, cursed int16 = 9, 27
)

// bench are item rules by which every item lasts toolDamage, diamonds repair it, spears are
// repaired by spears through the component, and each level of an enchantment is worth one.
type bench struct{}

func (bench) MaxDamage(string) int32 { return toolDamage }
func (bench) RepairRule(name string, other item.Stack) *item.RepairRule {
	if name != itemname.DiamondSpear || other.Name != name {
		return nil
	}
	return &item.RepairRule{Amount: item.RepairAmountOther}
}
func (bench) RepairedBy(_, material string) bool { return material == itemname.Diamond }
func (bench) AddEnchants(to, from item.Stack) item.Stack {
	return to.WithEnchants(append(to.Enchants(), from.Enchants()...))
}
func (bench) EnchantWeight(s item.Stack, _ bool) int32 {
	var sum int32
	s.EachEnchant(func(_, level int16) { sum += int32(level) })
	return sum
}
func (bench) OnlyCurses(s item.Stack, inputs ...item.Stack) (item.Stack, int) {
	var curses []item.Enchant
	for _, in := range inputs {
		for _, e := range in.Enchants() {
			if e.ID == cursed {
				curses = append(curses, e)
			}
		}
	}
	return s.WithEnchants(curses), len(curses)
}
func (b bench) EnchantRefund(s item.Stack) int32 { return b.EnchantWeight(s, false) }

// vanillaNumbers are an anvil's numbers as vanilla has them.
var vanillaNumbers = container.AnvilNumbers{
	TooExpensive: container.AnvilTooExpensive, NameLimit: container.AnvilNameOnly, StackCost: container.AnvilStackCost,
	MergeBonus: container.AnvilMergeBonus, RepairableBonus: container.AnvilRepairableBonus,
	MaterialShare: container.AnvilMaterialShare, MergeCost: container.AnvilMergeCost,
}

// pick is a pickaxe damaged so much.
func pick(damage int32) item.Stack {
	return item.Stack{Name: itemname.DiamondPickaxe, Count: 1}.WithDamage(damage)
}

// TestAnvil checks each way an anvil makes something: what comes out, its price and what it uses.
func TestAnvil(t *testing.T) {
	t.Parallel()
	spear := func(damage int32) item.Stack {
		return item.Stack{Name: itemname.DiamondSpear, Count: 1}.WithDamage(damage)
	}
	book := item.Stack{Name: itemname.EnchantedBook, Count: 1}.WithEnchant(sharp, 3)
	for _, c := range []struct {
		name         string
		use          container.AnvilUse
		damage, cost int32
		used         uint8
		repairCost   int32
		tooExpensive bool
		nothing      bool
	}{
		{name: "nothing", nothing: true},
		{name: "one item", use: container.AnvilUse{First: pick(5)}, nothing: true},
		{name: "name", use: container.AnvilUse{First: pick(5), Name: "Fizz"}, damage: 5, cost: 1},
		{name: "name after much work", use: container.AnvilUse{First: pick(5).WithRepairCost(63), Name: "Fizz"}, damage: 5, cost: container.AnvilNameOnly, repairCost: 63},
		{name: "material", use: container.AnvilUse{First: pick(60), Second: item.Stack{Name: itemname.Diamond, Count: 5}}, damage: 0, cost: 3, used: 3, repairCost: 1},
		{name: "two of a kind", use: container.AnvilUse{First: pick(80), Second: pick(70)}, damage: 38, cost: container.AnvilMergeCost, used: 1, repairCost: 1},
		{name: "two kinds", use: container.AnvilUse{First: pick(80), Second: spear(10)}, nothing: true},
		{name: "component", use: container.AnvilUse{First: spear(80), Second: spear(70)}, damage: 43, cost: 2, used: 1, repairCost: 1},
		{name: "book", use: container.AnvilUse{First: pick(80), Second: book}, damage: 80, cost: 3, used: 1, repairCost: 1},
		{name: "too expensive", use: container.AnvilUse{First: pick(80).WithRepairCost(63), Second: book}, damage: 80, cost: 66, used: 1, repairCost: 127, tooExpensive: true},
		{name: "creative", use: container.AnvilUse{First: pick(80).WithRepairCost(63), Second: book, Creative: true}, damage: 80, used: 1, repairCost: 127},
	} {
		got := container.VanillaAnvil(bench{}, vanillaNumbers, c.use)
		if got.Result.Empty() != c.nothing {
			t.Errorf("%s: made %+v", c.name, got)
			continue
		}
		if got.Result.Damage() != c.damage || got.Cost != c.cost || got.MinLevel != c.cost || got.SecondUsed != c.used || got.Result.RepairCost() != c.repairCost || got.TooExpensive != c.tooExpensive {
			t.Errorf("%s: %+v, damage %d, repair cost %d", c.name, got, got.Result.Damage(), got.Result.RepairCost())
		}
	}
}

// TestAnvilWorn checks the steps an anvil wears by.
func TestAnvilWorn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		block, next string
		ok          bool
	}{
		{blockname.Anvil, blockname.ChippedAnvil, true}, {blockname.DeprecatedAnvil, blockname.ChippedAnvil, true},
		{blockname.ChippedAnvil, blockname.DamagedAnvil, true}, {blockname.DamagedAnvil, "", true}, {blockname.Stone, "", false},
	} {
		if next, ok := container.AnvilWorn(c.block); next != c.next || ok != c.ok {
			t.Errorf("%s wears to %q, %v", c.block, next, ok)
		}
	}
}

// TestGrindstone checks what a grindstone keeps, merges and pays back.
func TestGrindstone(t *testing.T) {
	t.Parallel()
	book := func(id int16) item.Stack {
		return item.Stack{Name: itemname.EnchantedBook, Count: 1}.WithEnchant(id, 2)
	}
	stone := func(first, second item.Stack) container.GrindstoneResult {
		return container.VanillaGrindstone(bench{}, container.GrindstoneBonusShare, first, second)
	}
	if got := stone(pick(5), item.Stack{}); !got.Result.Empty() {
		t.Errorf("a plain item makes %+v", got)
	}
	trimmed := pick(5).WithEnchant(sharp, 1).WithTag(item.TrimTag, map[string]any{})
	if got := stone(trimmed, item.Stack{}); !got.Result.Empty() {
		t.Errorf("a trimmed item in the first slot makes %+v", got)
	}
	if got := stone(item.Stack{}, trimmed); got.Result.Empty() {
		t.Error("a trimmed item in the second slot makes nothing")
	}
	if got := stone(book(sharp), item.Stack{}); got.Result.Name != itemname.Book || got.Experience != 2 {
		t.Errorf("a book makes %+v", got)
	}
	if got := stone(book(cursed), item.Stack{}); got.Result.Name != itemname.EnchantedBook || got.Result.RepairCost() != 1 {
		t.Errorf("a cursed book makes %+v", got)
	}
	got := stone(pick(80).WithEnchant(sharp, 1), pick(70))
	if want := int32(80 + 70 - toolDamage - toolDamage/container.GrindstoneBonusShare); got.Result.Damage() != want || got.Result.Tag[nbtkey.Ench] != nil {
		t.Errorf("two make %+v, want damage %d", got, want)
	}
}
