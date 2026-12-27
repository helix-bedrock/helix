package trade

import (
	"encoding/json"
	"math"

	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix/game/item"
)

// Trader is who offers are made for: its random numbers, what it is, and the items of its world.
type Trader interface {
	// NextInt draws a number from 0 up to but not n.
	NextInt(n int32) int32
	// Test reports whether the trader passes a filter; nil always passes.
	Test(f *definition.Filter) bool
	// TradeItem makes a stack of an item, false if there is no such item.
	TradeItem(name string, aux int16, count int32) (item.Stack, bool)
	// TradeFunction runs a function on what a trade gives and returns what it does to the price.
	TradeFunction(st *item.Stack, f *Function) Cost
	// NextNetID numbers an offer for the clients.
	NextNetID() int32
}

// Cost is what the functions of a trade's give do to the count of its first want.
type Cost struct {
	// Price takes the place of the table's count, 0 for none.
	Price int32
	// Extra comes on top: an enchanted tool costs the level it was enchanted at more.
	Extra int32
}

// Make makes a trader's offers from the table: every tier at once, each group's num_to_select
// trades shuffled out of it. The order of the draws is BDS's.
func (t *Table) Make(who Trader) (list []Offer, tierExp []int32) {
	for ti := range t.Tiers {
		tier := &t.Tiers[ti]
		for gi := range tier.Groups {
			for _, e := range tier.Groups[gi].pick(who) {
				if off, ok := e.offer(who, int32(ti)); ok { //nolint:gosec // few tiers
					list = append(list, off)
				}
			}
		}
		tierExp = append(tierExp, tier.TotalExpRequired)
	}
	return list, tierExp
}

// pick is the group's trades for one trader: all, or NumToSelect after a shuffle.
func (g *Group) pick(who Trader) []Entry {
	if g.NumToSelect <= 0 || int(g.NumToSelect) >= len(g.Trades) {
		return g.Trades
	}
	order := make([]int, len(g.Trades))
	for i := range order {
		order[i] = i
	}
	for i := len(order) - 1; i > 0; i-- {
		j := int(who.NextInt(int32(i + 1))) //nolint:gosec // small
		order[i], order[j] = order[j], order[i]
	}
	chosen := make([]Entry, 0, g.NumToSelect)
	for _, k := range order[:g.NumToSelect] {
		chosen = append(chosen, g.Trades[k])
	}
	return chosen
}

// offer turns a table trade into an offer: its wants and give after filters, a random choice
// and quantity for each, and the give's functions. False when nothing is left to ask for or
// give.
func (e *Entry) offer(who Trader, tier int32) (Offer, bool) {
	var wants []item.Stack
	var mults []float32
	for i := range e.Wants {
		it, mult, _, ok := e.Wants[i].stack(who)
		if ok {
			wants, mults = append(wants, it), append(mults, mult)
		}
	}
	if len(wants) == 0 || len(e.Gives) == 0 {
		return Offer{}, false
	}
	sell, _, cost, ok := e.Gives[0].stack(who)
	if !ok {
		return Offer{}, false
	}
	price := int32(wants[0].Count)
	if cost.Price > 0 {
		price = cost.Price
	}
	wants[0].Count = uint8(min(price+cost.Extra, math.MaxUint8)) //nolint:gosec // bounded
	off := Offer{BuyA: wants[0], Sell: sell, BaseA: int32(wants[0].Count), MultA: mults[0], Tier: tier,
		TraderExp: e.TraderExp, MaxUses: e.MaxUses, RewardExp: e.RewardExp}
	if len(wants) > 1 {
		off.BuyB, off.BaseB, off.MultB = wants[1], int32(wants[1].Count), mults[1]
	}
	off.NetID = who.NextNetID()
	return off, true
}

// stack makes one want or give: a random choice among those the filters let through, its item
// and quantity, and its functions. cost is what these do to the price.
func (it *Item) stack(who Trader) (st item.Stack, mult float32, cost Cost, ok bool) {
	if len(it.Choice) != 0 {
		var pass []*Item
		for i := range it.Choice {
			if c := &it.Choice[i]; who.Test(c.filter) {
				pass = append(pass, c)
			}
		}
		if len(pass) == 0 {
			return item.Stack{}, 0, Cost{}, false
		}
		it = pass[who.NextInt(int32(len(pass)))] //nolint:gosec // small
	} else if !who.Test(it.filter) {
		return item.Stack{}, 0, Cost{}, false
	}
	name, aux := item.Named(it.Item)
	count := it.Quantity.Min
	if it.Quantity.Max > count {
		count += who.NextInt(it.Quantity.Max - count)
	}
	st, made := who.TradeItem(name, aux, count)
	if !made {
		return item.Stack{}, 0, Cost{}, false
	}
	for _, raw := range it.Functions {
		var f Function
		if json.Unmarshal(raw, &f) != nil {
			continue
		}
		c := who.TradeFunction(&st, &f)
		cost.Price = max(cost.Price, c.Price)
		cost.Extra += c.Extra
	}
	return st, it.PriceMultiplier, cost, true
}
