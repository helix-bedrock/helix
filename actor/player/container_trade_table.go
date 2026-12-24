package player

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/helix-bedrock/entity/definition"
	files "github.com/helix-bedrock/helix-data/data/files"
	"github.com/helix-bedrock/world/nbtkey"
)

// The trade tables' files.
const (
	// tradesPath is where the trade tables are in helix-data's vanilla pack.
	tradesPath = "vanilla/trading"
)

// tradeTable is a trade table file.
type tradeTable struct{ Tiers []tradeTier }

// tradeTier is one tier: the experience it opens at and its trades in groups. A tier that
// lists its trades without groups has one group taken whole.
type tradeTier struct {
	TotalExpRequired int32
	Groups           []tradeGroup
}

// tradeGroup is a group the tier picks NumToSelect trades from; -1 takes them all.
type tradeGroup struct {
	NumToSelect int32        `json:"num_to_select"`
	Trades      []tradeEntry `json:"trades"`
}

// UnmarshalJSON reads a group; without num_to_select it is taken whole.
func (g *tradeGroup) UnmarshalJSON(b []byte) error {
	type plain tradeGroup
	*g = tradeGroup{NumToSelect: -1}
	return json.Unmarshal(b, (*plain)(g))
}

// tradeEntry is one trade of a table. Weight is its share when a group picks some of its
// trades; it is only checked, the picks do not use it yet (no vanilla table has one).
type tradeEntry struct {
	Wants     []tradeItem `json:"wants"`
	Gives     []tradeItem `json:"gives"`
	TraderExp int32       `json:"trader_exp"`
	MaxUses   int32       `json:"max_uses"`
	RewardExp bool        `json:"reward_exp"`
	Weight    int32       `json:"weight"`
}

// UnmarshalJSON reads a trade with the defaults of what it leaves out.
func (e *tradeEntry) UnmarshalJSON(b []byte) error {
	type plain tradeEntry
	*e = tradeEntry{TraderExp: 1, MaxUses: 7, RewardExp: true, Weight: 1}
	return json.Unmarshal(b, (*plain)(e))
}

// parseTradeTable reads a trade table file. As on BDS a tier or group without a list of
// trades, a weight below 1 and a group that asks for more trades than it has fail the whole
// table, while a trade that wants or gives nothing is left out.
func parseTradeTable(raw []byte) (*tradeTable, error) {
	var file struct {
		Tiers []struct {
			TotalExpRequired *int32       `json:"total_exp_required"`
			Groups           []tradeGroup `json:"groups"`
			Trades           []tradeEntry `json:"trades"`
		} `json:"tiers"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	if file.Tiers == nil {
		return nil, errors.New("tiers must be a list")
	}
	t := &tradeTable{}
	for i, in := range file.Tiers {
		tier := tradeTier{TotalExpRequired: int32(i), Groups: in.Groups} //nolint:gosec // few tiers
		if in.TotalExpRequired != nil {
			tier.TotalExpRequired = *in.TotalExpRequired
		}
		if tier.Groups == nil {
			tier.Groups = []tradeGroup{{NumToSelect: -1, Trades: in.Trades}}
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
func (g *tradeGroup) check() error {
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

// tradeItem is a want or give: an item, or a choice of items, each with its filters.
type tradeItem struct {
	Item            string            `json:"item"`
	Quantity        tradeRange        `json:"quantity"`
	PriceMultiplier float32           `json:"price_multiplier"`
	Functions       []json.RawMessage `json:"functions"`
	Filters         json.RawMessage   `json:"filters"`
	Choice          []tradeItem       `json:"choice"`
	filter          *definition.Filter
}

// UnmarshalJSON reads a want or give: one of the item, unless it has a quantity. The least
// wins over a smaller most.
func (it *tradeItem) UnmarshalJSON(b []byte) error {
	type plain tradeItem
	*it = tradeItem{Quantity: tradeRange{Min: 1, Max: 1}}
	if err := json.Unmarshal(b, (*plain)(it)); err != nil {
		return err
	}
	it.Quantity.Max = max(it.Quantity.Min, it.Quantity.Max)
	return nil
}

// tradeFunction is one function on a give.
type tradeFunction struct {
	Function           string     `json:"function"`
	Levels             tradeRange `json:"levels"`
	Values             tradeRange `json:"values"`
	Treasure           bool       `json:"treasure"`
	ID                 string     `json:"id"`
	Destination        string     `json:"destination"`
	BaseCost           *int32     `json:"base_cost"`
	BaseRandomCost     *int32     `json:"base_random_cost"`
	PerLevelCost       *int32     `json:"per_level_cost"`
	PerLevelRandomCost *int32     `json:"per_level_random_cost"`
}

// tradeRange is a number or {min, max}.
type tradeRange struct{ Min, Max int32 }

func (r *tradeRange) UnmarshalJSON(b []byte) error {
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

// loadTradeTables reads every trade table in helix-data's vanilla pack, by the path the
// components name ("trading/economy_trades/farmer_trades.json"). Runs: boot.
func (s *Host) loadTradeTables() error {
	s.tradeTables = map[string]*tradeTable{}
	return fs.WalkDir(files.Files(), tradesPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".json") {
			return err
		}
		raw, err := fs.ReadFile(files.Files(), path)
		if err != nil {
			return fmt.Errorf("player: trade table %s: %w", path, err)
		}
		t, err := parseTradeTable(raw)
		if err != nil {
			s.log.Debug("trade table not read", "path", path, "err", err)
			return nil
		}
		s.compileTradeFilters(t)
		s.tradeTables[strings.TrimPrefix(path, "vanilla/")] = t
		return nil
	})
}

// compileTradeFilters reads every item's filters once.
func (s *Host) compileTradeFilters(t *tradeTable) {
	var compile func(items []tradeItem)
	compile = func(items []tradeItem) {
		for i := range items {
			it := &items[i]
			if len(it.Filters) != 0 {
				f, err := s.mobs.ParseFilter(it.Filters)
				if err != nil {
					s.log.Debug("trade filter not read", "item", it.Item, "err", err)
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

// tradeItem makes a stack of a trade's item, a block item with its block.
func (s *Host) tradeItem(name string, aux int16, count int32) (ItemStack, bool) {
	if _, ok := s.reg.Items.ByName(name); !ok || count <= 0 {
		return ItemStack{}, false
	}
	it := ItemStack{Name: name, Meta: aux, Count: uint8(min(count, 255))} //nolint:gosec // bounded
	if id, ok := s.reg.Blocks.Block(name); ok {
		blocks := s.reg.Blocks
		it.Block = map[string]any{nbtkey.BlockName: blocks.Name(id), nbtkey.States: blocks.States(id), nbtkey.Version: blocks.Version(id)}
	}
	return it, true
}
