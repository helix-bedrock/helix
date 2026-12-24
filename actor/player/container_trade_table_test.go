package player

import (
	"io/fs"
	"testing"

	"github.com/helix-bedrock/helix-data/data/files"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
)

// tradeJSON is a table of one tier with one group: its keys before the trades, and the trades.
func tradeJSON(group, trades string) string {
	return `{"tiers":[{"groups":[{` + group + `"trades":[` + trades + `]}]}]}`
}

// TestParseTradeTableRefuses checks what fails a whole trade table.
func TestParseTradeTableRefuses(t *testing.T) {
	const trade = `{"wants":[{"item":"a:b"}],"gives":[{"item":"a:c"}]}`
	for name, raw := range map[string]string{
		"no tiers":        `{}`,
		"tiers no list":   `{"tiers":"x"}`,
		"groups no list":  `{"tiers":[{"groups":"x"}]}`,
		"no trades":       `{"tiers":[{}]}`,
		"weight":          tradeJSON("", `{"weight":-1,"wants":[{"item":"a:b"}],"gives":[{"item":"a:c"}]}`),
		"too many picked": tradeJSON(`"num_to_select":2,`, trade),
		"empty left out":  tradeJSON(`"num_to_select":2,`, trade+`,{"wants":[],"gives":[{"item":"a:c"}]}`),
	} {
		if _, err := parseTradeTable([]byte(raw)); err == nil {
			t.Errorf("%s: read, want an error", name)
		}
	}
}

// TestParseTradeTableDefaults checks what a table may leave out.
func TestParseTradeTableDefaults(t *testing.T) {
	got, err := parseTradeTable([]byte(`{"tiers":[{"groups":[{"trades":[]}]},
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
	if q := e.Wants[0].Quantity; q != (tradeRange{5, 5}) {
		t.Errorf("want quantity %v, want 5", q)
	}
	if q := e.Gives[0].Quantity; q != (tradeRange{1, 1}) {
		t.Errorf("give quantity %v, want 1", q)
	}
}

// TestTradeItems checks that every item of the trade tables is an item of today, and what the old names
// with an aux value mean.
func TestTradeItems(t *testing.T) {
	h := testPlayer(t).s
	var check func(table string, items []tradeItem)
	check = func(table string, items []tradeItem) {
		for _, it := range items {
			check(table, it.Choice)
			if it.Item == "" {
				continue
			}
			name, aux := item.Named(it.Item)
			if _, ok := h.tradeItem(name, aux, 1); !ok {
				t.Errorf("%s: there is no item %s (%s %d)", table, it.Item, name, aux)
			}
		}
	}
	err := fs.WalkDir(files.Files(), "vanilla/trading", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := fs.ReadFile(files.Files(), path)
		if err != nil {
			return err
		}
		table, err := parseTradeTable(raw)
		if err != nil {
			return err
		}
		for _, tier := range table.Tiers {
			for _, g := range tier.Groups {
				for _, e := range g.Trades {
					check(path, e.Wants)
					check(path, e.Gives)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for old, want := range map[string]ItemStack{
		"minecraft:bucket:2": {Name: itemname.CodBucket}, "bucket:10": {Name: itemname.LavaBucket}, "bucket": {Name: itemname.Bucket},
		"minecraft:dye:4": {Name: itemname.LapisLazuli}, "minecraft:emptyMap": {Name: itemname.EmptyMap},
		"minecraft:potion:8": {Name: itemname.Potion, Meta: 8}, "minecraft:carrotonastick": {Name: itemname.CarrotOnAStick},
		"my:own:3": {Name: "my:own", Meta: 3}, "my:own": {Name: "my:own"},
	} {
		if name, aux := item.Named(old); name != want.Name || aux != want.Meta {
			t.Errorf("%s is %s %d, want %s %d", old, name, aux, want.Name, want.Meta)
		}
	}
}
