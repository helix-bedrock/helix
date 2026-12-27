// Package trade holds what villagers and wandering traders trade by, as BDS 1.26.70 does it: the
// trade tables of the game's data (Table), the offers a trader makes from one (Trader, Make), and
// an offer's price, restock and saved form (Offer, Offers). Who trades with whom, the window and
// the rewards are in actor/player.
//
// API: advanced (follows the game's trade tables, which may change with Minecraft versions).
package trade

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"strings"

	"github.com/helix-bedrock/entity/definition"
	files "github.com/helix-bedrock/helix-data/data/files"
	"github.com/helix-bedrock/helix/game/item"
)

// tablesPath is where the trade tables are in helix-data's vanilla pack.
const tablesPath = "vanilla/trading"

// Table is a trade table file.
type Table struct {
	// Tiers are the levels of the trader, the first one first.
	Tiers []Tier
}

// Tier is one tier: the experience it opens at and its trades in groups. A tier that lists its
// trades without groups has one group taken whole.
type Tier struct {
	// TotalExpRequired is the experience the tier opens at.
	TotalExpRequired int32
	// Groups are the tier's trades.
	Groups []Group
}

// Group is a group the tier picks NumToSelect trades from; -1 takes them all.
type Group struct {
	// NumToSelect is how many of the trades a trader gets, -1 for all.
	NumToSelect int32 `json:"num_to_select"`
	// Trades are what the group picks from.
	Trades []Entry `json:"trades"`
}

// UnmarshalJSON reads a group; without num_to_select it is taken whole.
func (g *Group) UnmarshalJSON(b []byte) error {
	type plain Group
	*g = Group{NumToSelect: -1}
	return json.Unmarshal(b, (*plain)(g))
}

// Entry is one trade of a table.
type Entry struct {
	// Wants are the one or two items the trader asks for.
	Wants []Item `json:"wants"`
	// Gives is what the trader hands over; only the first one counts.
	Gives []Item `json:"gives"`
	// TraderExp is the experience the trader gets from a trade.
	TraderExp int32 `json:"trader_exp"`
	// MaxUses is how often it can be traded before a restock.
	MaxUses int32 `json:"max_uses"`
	// RewardExp is set when the player gets experience.
	RewardExp bool `json:"reward_exp"`
	// Weight is the trade's share when a group picks some of its trades; it is only checked, the
	// picks do not use it yet (no vanilla table has one).
	Weight int32 `json:"weight"`
}

// UnmarshalJSON reads a trade with the defaults of what it leaves out.
func (e *Entry) UnmarshalJSON(b []byte) error {
	type plain Entry
	*e = Entry{TraderExp: 1, MaxUses: 7, RewardExp: true, Weight: 1}
	return json.Unmarshal(b, (*plain)(e))
}

// ParseTable reads a trade table file. As on BDS a tier or group without a list of trades, a
// weight below 1 and a group that asks for more trades than it has fail the whole table, while a
// trade that wants or gives nothing is left out.
func ParseTable(raw []byte) (*Table, error) {
	var file struct {
		Tiers []struct {
			TotalExpRequired *int32  `json:"total_exp_required"`
			Groups           []Group `json:"groups"`
			Trades           []Entry `json:"trades"`
		} `json:"tiers"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	if file.Tiers == nil {
		return nil, errors.New("tiers must be a list")
	}
	t := &Table{}
	for i, in := range file.Tiers {
		tier := Tier{TotalExpRequired: int32(i), Groups: in.Groups} //nolint:gosec // few tiers
		if in.TotalExpRequired != nil {
			tier.TotalExpRequired = *in.TotalExpRequired
		}
		if tier.Groups == nil {
			tier.Groups = []Group{{NumToSelect: -1, Trades: in.Trades}}
		}
		for gi := range tier.Groups {
			if err := tier.Groups[gi].check(); err != nil {
				return nil, fmt.Errorf("tier %d, group %d: %w", i, gi, err)
			}
		}
		t.Tiers = append(t.Tiers, tier)
	}
	return t, nil
}

// check leaves out the trades that want or give nothing and reports what the group cannot
// have.
func (g *Group) check() error {
	if g.Trades == nil {
		return errors.New("trades must be a list")
	}
	kept := g.Trades[:0]
	for _, e := range g.Trades {
		if len(e.Wants) == 0 || len(e.Gives) == 0 {
			continue
		}
		if e.Weight <= 0 {
			return fmt.Errorf("weight %d is below 1", e.Weight)
		}
		kept = append(kept, e)
	}
	g.Trades = kept
	if int(g.NumToSelect) > len(kept) {
		return fmt.Errorf("num_to_select is %d for %d trades", g.NumToSelect, len(kept))
	}
	return nil
}

// Item is a want or give: an item, or a choice of items, each with its filters.
type Item struct {
	// Item is the item's name as the table writes it, which may be an old one (item.Named).
	Item string `json:"item"`
	// Quantity is how many.
	Quantity Range `json:"quantity"`
	// PriceMultiplier is how much demand and discounts move the price.
	PriceMultiplier float32 `json:"price_multiplier"`
	// Functions change the item, each a Function.
	Functions []json.RawMessage `json:"functions"`
	// Filters is the test the trader must pass for the item to count, empty for none.
	Filters json.RawMessage `json:"filters"`
	// Choice are the items one is picked from; Item is not used then.
	Choice []Item `json:"choice"`
	// filter is Filters as Load read it, nil for none.
	filter *definition.Filter
}

// UnmarshalJSON reads a want or give: one of the item, unless it has a quantity. The least
// wins over a smaller most.
func (it *Item) UnmarshalJSON(b []byte) error {
	type plain Item
	*it = Item{Quantity: Range{Min: 1, Max: 1}}
	if err := json.Unmarshal(b, (*plain)(it)); err != nil {
		return err
	}
	it.Quantity.Max = max(it.Quantity.Min, it.Quantity.Max)
	return nil
}

// Function is one function on a give. Which fields it has depends on its name.
type Function struct {
	// Function is its name, as in a loot table (loot.FunctionEnchantWithLevels and so on).
	Function string `json:"function"`
	// Levels are the levels an enchantment is made with.
	Levels Range `json:"levels"`
	// Values are the aux values random_aux_value picks from.
	Values Range `json:"values"`
	// Treasure lets treasure enchantments in.
	Treasure bool `json:"treasure"`
	// ID is the potion of set_potion.
	ID string `json:"id"`
	// Destination is the structure an exploration map leads to.
	Destination string `json:"destination"`
	// BaseCost is a traded book's price before its level counts, nil for defaultBaseCost.
	BaseCost *int32 `json:"base_cost"`
	// BaseRandomCost is the random part of BaseCost, nil for defaultBaseRandomCost.
	BaseRandomCost *int32 `json:"base_random_cost"`
	// PerLevelCost is the price of each level, nil for defaultPerLevelCost.
	PerLevelCost *int32 `json:"per_level_cost"`
	// PerLevelRandomCost is the random part of each level, nil for defaultPerLevelRandomCost.
	PerLevelRandomCost *int32 `json:"per_level_random_cost"`
}

// What a traded book costs when its table does not say.
const (
	// defaultBaseCost stands in for Function.BaseCost.
	defaultBaseCost = 2
	// defaultBaseRandomCost stands in for Function.BaseRandomCost.
	defaultBaseRandomCost = 5
	// defaultPerLevelCost stands in for Function.PerLevelCost.
	defaultPerLevelCost = 3
	// defaultPerLevelRandomCost stands in for Function.PerLevelRandomCost.
	defaultPerLevelRandomCost = 10
)

// BookPrice is what a book with an enchantment of the level costs: base_cost +
// random(base_random_cost + level * per_level_random_cost) + level * per_level_cost. It draws
// once from random, which gives a number from 0 up to but not n.
func (f *Function) BookPrice(level int32, random func(n int32) int32) int32 {
	val := func(p *int32, def int32) int32 {
		if p != nil {
			return *p
		}
		return def
	}
	base, baseRand := val(f.BaseCost, defaultBaseCost), val(f.BaseRandomCost, defaultBaseRandomCost)
	perRand, per := val(f.PerLevelRandomCost, defaultPerLevelRandomCost), val(f.PerLevelCost, defaultPerLevelCost)
	return random(max(baseRand+level*perRand, 1)) + base + level*per
}

// The dyes of random_dye: one always, and the chances of a second and a third.
const (
	secondDyeChance = 0.3
	thirdDyeChance  = 0.2
)

// Dice are the random numbers of random_dye.
type Dice interface {
	// NextInt draws a number from 0 up to but not n.
	NextInt(n int32) int32
	// NextFloat draws a number from 0 up to but not 1.
	NextFloat() float32
}

// RandomColour is the colour random_dye gives, as ARGB: the mean of one to three random dyes.
func RandomColour(d Dice) uint32 {
	var sum [3]uint32
	var n uint32
	add := func() {
		c := item.DyeColour(uint8(d.NextInt(item.ColorMask + 1))) //nolint:gosec // 16 dyes
		for i := range sum {
			sum[i] += c >> (8 * i) & math.MaxUint8
		}
		n++
	}
	add()
	for _, chance := range [...]float32{secondDyeChance, thirdDyeChance} {
		if d.NextFloat() < chance {
			add()
		}
	}
	colour := uint32(math.MaxUint8) << 24
	for i := range sum {
		colour |= sum[i] / n << (8 * i)
	}
	return colour
}

// Range is a number or {min, max}.
type Range struct {
	// Min is the least, Max the most.
	Min, Max int32
}

// UnmarshalJSON reads one number as both ends, or the two ends.
func (r *Range) UnmarshalJSON(b []byte) error {
	var n float64
	if json.Unmarshal(b, &n) == nil {
		r.Min, r.Max = int32(n), int32(n)
		return nil
	}
	var o struct{ Min, Max float64 }
	if err := json.Unmarshal(b, &o); err != nil {
		return err
	}
	r.Min, r.Max = int32(o.Min), int32(o.Max)
	return nil
}

// FilterParser reads the filters of a want or give.
type FilterParser func(raw []byte) (*definition.Filter, error)

// Load reads every trade table in helix-data's vanilla pack, by the path the components name
// ("trading/economy_trades/farmer_trades.json"). A table that cannot be read is logged and left
// out. With an error the tables read before it are returned too.
func Load(filter FilterParser, log *slog.Logger) (map[string]*Table, error) {
	tables := map[string]*Table{}
	err := fs.WalkDir(files.Files(), tablesPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".json") {
			return err
		}
		raw, err := fs.ReadFile(files.Files(), path)
		if err != nil {
			return fmt.Errorf("trade: table %s: %w", path, err)
		}
		t, err := ParseTable(raw)
		if err != nil {
			log.Debug("trade table not read", "path", path, "err", err)
			return nil
		}
		t.compileFilters(filter, log)
		tables[strings.TrimPrefix(path, "vanilla/")] = t
		return nil
	})
	return tables, err
}

// compileFilters reads every item's filters once.
func (t *Table) compileFilters(filter FilterParser, log *slog.Logger) {
	var compile func(items []Item)
	compile = func(items []Item) {
		for i := range items {
			it := &items[i]
			if len(it.Filters) != 0 {
				f, err := filter(it.Filters)
				if err != nil {
					log.Debug("trade filter not read", "item", it.Item, "err", err)
				}
				it.filter = f
			}
			compile(it.Choice)
		}
	}
	for ti := range t.Tiers {
		for _, g := range t.Tiers[ti].Groups {
			for _, e := range g.Trades {
				compile(e.Wants)
				compile(e.Gives)
			}
		}
	}
}
