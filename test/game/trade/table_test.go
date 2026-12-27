package trade_test

import (
	"testing"

	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/trade"
)

// tradeJSON is a table of one tier with one group: its keys before the trades, and the trades.
func tradeJSON(group, trades string) string {
	return `{"tiers":[{"groups":[{` + group + `"trades":[` + trades + `]}]}]}`
}

// TestParseTradeTableRefuses checks what fails a whole trade table.
func TestParseTradeTableRefuses(t *testing.T) {
	const entry = `{"wants":[{"item":"a:b"}],"gives":[{"item":"a:c"}]}`
	for name, raw := range map[string]string{
		"no tiers":        `{}`,
		"tiers no list":   `{"tiers":"x"}`,
		"groups no list":  `{"tiers":[{"groups":"x"}]}`,
		"no trades":       `{"tiers":[{}]}`,
		"weight":          tradeJSON("", `{"weight":-1,"wants":[{"item":"a:b"}],"gives":[{"item":"a:c"}]}`),
		"too many picked": tradeJSON(`"num_to_select":2,`, entry),
		"empty left out":  tradeJSON(`"num_to_select":2,`, entry+`,{"wants":[],"gives":[{"item":"a:c"}]}`),
	} {
		if _, err := trade.ParseTable([]byte(raw)); err == nil {
			t.Errorf("%s: read, want an error", name)
		}
	}
}

// TestParseTradeTableDefaults checks what a table may leave out.
func TestParseTradeTableDefaults(t *testing.T) {
	got, err := trade.ParseTable([]byte(`{"tiers":[{"groups":[{"trades":[]}]},
		{"trades":[{"wants":[{"item":"a:b","quantity":{"min":5,"max":4}}],"gives":[{"item":"a:c"}]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if a, b := got.Tiers[0].TotalExpRequired, got.Tiers[1].TotalExpRequired; a != 0 || b != 1 {
		t.Errorf("tiers open at %d and %d, want 0 and 1", a, b)
	}
	g := got.Tiers[1].Groups[0]
	if g.NumToSelect != -1 {
		t.Errorf("num_to_select %d, want -1", g.NumToSelect)
	}
	e := g.Trades[0]
	if e.TraderExp != 1 || e.MaxUses != 7 || !e.RewardExp || e.Weight != 1 {
		t.Errorf("trade defaults %+v", e)
	}
	if q := e.Wants[0].Quantity; q != (trade.Range{Min: 5, Max: 5}) {
		t.Errorf("want quantity %v, want 5", q)
	}
	if q := e.Gives[0].Quantity; q != (trade.Range{Min: 1, Max: 1}) {
		t.Errorf("give quantity %v, want 1", q)
	}
}

// TestDiscountedTrade checks that only a price under the base price counts.
func TestDiscountedTrade(t *testing.T) {
	for count, want := range map[uint8]bool{9: true, 10: false, 11: false} {
		off := trade.Offer{BaseA: 10, BuyA: item.Stack{Name: itemname.Emerald, Count: count}}
		if off.Discounted() != want {
			t.Errorf("paying %d of 10: %v", count, !want)
		}
	}
}

// smith is a trader whose dice always show the highest number, and whose tools are enchanted at a level.
type smith struct{ level int32 }

func (smith) NextInt(n int32) int32        { return n - 1 }
func (smith) NextFloat() float32           { return 0 }
func (smith) Test(*definition.Filter) bool { return true }
func (smith) NextNetID() int32             { return 1 }
func (s smith) TradeFunction(*item.Stack, *trade.Function) trade.Cost {
	return trade.Cost{Extra: s.level}
}

func (smith) TradeItem(name string, aux int16, count int32) (item.Stack, bool) {
	return item.Stack{Name: name, Meta: aux, Count: uint8(count)}, true //nolint:gosec // small
}

// TestEnchantedToolCostsItsLevel checks the level a tool was enchanted at comes on top of its price.
func TestEnchantedToolCostsItsLevel(t *testing.T) {
	table, err := trade.ParseTable([]byte(`{"tiers":[{"groups":[{"trades":[{"wants":[{"item":"minecraft:emerald","quantity":3}],
		"gives":[{"item":"minecraft:iron_pickaxe","functions":[{"function":"enchant_with_levels"}]}]}]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	list, _ := table.Make(smith{level: 12})
	if len(list) != 1 || list[0].BaseA != 15 || list[0].BuyA.Count != 15 {
		t.Errorf("offers are %+v, want one at 15 emeralds", list)
	}
}

// TestRandomColourMixesDyes checks three dyes of one colour give that colour, whole.
func TestRandomColourMixesDyes(t *testing.T) {
	if got, want := trade.RandomColour(smith{}), 0xFF000000|item.DyeColour(item.ColorMask); got != want {
		t.Errorf("the colour is %#x, want %#x", got, want)
	}
}
