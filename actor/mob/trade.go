package mob

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/filtername"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/protocol"
)

// The mob's side of trading: the synced trade data, the trade components and what
// trade_interest shows. The offers themselves are the engine's (the player package's
// trade.go): it gives the mob what each offer wants and sells.

// BDS's actor data keys for trading.
const (
	// DataTradeTarget is the player in the trade window (68), DataTradeTier the tier
	// (101), DataMaxTradeTier the table's last tier (102), DataTradeExperience the
	// experience (103).
	DataTradeTarget     = protocol.EntityDataKeyTradeTarget
	DataTradeTier       = protocol.EntityDataKeyTradeTier
	DataMaxTradeTier    = protocol.EntityDataKeyMaxTradeTier
	DataTradeExperience = protocol.EntityDataKeyTradeExperience
	// DataLowCuredDiscount and DataHighCuredDiscount are the cured discounts on the low and
	// high tier price (114, 115), DataNearbyCuredDiscount the legacy formula's nearby one
	// (116) and DataNearbyCuredStamp the tick it runs out (117).
	DataLowCuredDiscount    = protocol.EntityDataKeyLowTierCuredTradeDiscount
	DataHighCuredDiscount   = protocol.EntityDataKeyHighTierCuredTradeDiscount
	DataNearbyCuredDiscount = protocol.EntityDataKeyNearbyCuredTradeDiscount
	DataNearbyCuredStamp    = protocol.EntityDataKeyNearbyCuredDiscountTimeStamp
)

// TradeWant is one offer as trade_interest reads it.
type TradeWant struct {
	BuyA, BuyB, Sell behavior.Item
	Tier             int32
	// Uses and MaxUses are how often the offer was used since the last
	// restock and how often it may be; a negative MaxUses has no limit.
	Uses, MaxUses int32
}

// tradeState is the mob's trade state.
type tradeState struct {
	wants []TradeWant
	// made is set once the engine made the offers.
	made bool
}

// TradeTable is minecraft:economy_trade_table, nil without one. A villager loses it when it
// loses its profession: the engine drops the offers then (the reroll).
func (m *Mob) TradeTable() *state.EconomyTradeTableConfig {
	if m.states == nil {
		return nil
	}
	return m.states.EconomyTradeTable
}

// HasTradeTable reports minecraft:economy_trade_table.
func (m *Mob) HasTradeTable() bool { return m.TradeTable() != nil }

// Resupplying reports minecraft:trade_resupply, which the work goals add on arrival and the
// bed schedule takes away: the engine restocks once each time it appears.
func (m *Mob) Resupplying() bool {
	return m.states != nil && m.states.Markers[componentname.TradeResupply]
}

// intData is an int actor data value the mob holds, 0 for none.
func (m *Mob) intData(key int) int32 {
	for _, d := range m.data {
		if d.Key == key {
			if v, ok := d.Value.(int32); ok {
				return v
			}
		}
	}
	return 0
}

// TradeTier is the trade tier (actor data 101).
func (m *Mob) TradeTier() int32 { return m.intData(DataTradeTier) }

// TradeExperience is the trade experience (actor data 103).
func (m *Mob) TradeExperience() int32 { return m.intData(DataTradeExperience) }

// MaxTradeTier is the table's last tier (actor data 102).
func (m *Mob) MaxTradeTier() int32 { return m.intData(DataMaxTradeTier) }

// SetTradeTier writes the trade tier. Runs: the mob's region, outside its think.
func (m *Mob) SetTradeTier(v int32) { m.setData(DataTradeTier, v) }

// SetTradeExperience writes the trade experience. Runs: as SetTradeTier.
func (m *Mob) SetTradeExperience(v int32) { m.setData(DataTradeExperience, v) }

// SetMaxTradeTier writes the highest trade tier. Runs: as SetTradeTier.
func (m *Mob) SetMaxTradeTier(v int32) { m.setData(DataMaxTradeTier, v) }

// IntData is an int actor data value the mob holds, false when it has none.
// Runs: the mob's region, outside its think.
func (m *Mob) IntData(key int) (int32, bool) {
	for _, d := range m.data {
		if d.Key == key {
			v, ok := d.Value.(int32)
			return v, ok
		}
	}
	return 0, false
}

// SetIntData writes an int actor data value. Runs: the mob's region, outside its think.
func (m *Mob) SetIntData(key int, v int32) { m.setData(key, v) }

// SetTradingPlayer sets the player in the trade window (NoID for none) and its actor data,
// which trade_with_player and look_at_trading_player read.
func (m *Mob) SetTradingPlayer(id behavior.ID) {
	m.dw.trading = id
	if id == behavior.NoID {
		m.setData(DataTradeTarget, int64(0))
		return
	}
	m.setData(DataTradeTarget, int64(id))
}

// SetTradeWants gives the mob what its offers want and sell, nil when it has none yet.
// Runs: outside its think.
func (m *Mob) SetTradeWants(w []TradeWant) {
	m.trade.wants, m.trade.made = append(m.trade.wants[:0], w...), w != nil
}

// tradeSupply is has_trade_supply, matching BDS: the mob trades and has an offer that is not
// used up, or its offers are not made yet.
func (m *Mob) tradeSupply() bool {
	if !m.HasTradeTable() {
		return false
	}
	return !m.trade.made || slices.ContainsFunc(m.trade.wants, func(w TradeWant) bool {
		return w.MaxUses < 0 || w.Uses < w.MaxUses
	})
}

// --- behavior.TradeInterested ---

// HeldItem is the player's selected item.
func (m *Mob) HeldItem(id behavior.ID) behavior.Item {
	if m.v.r == nil {
		return behavior.Item{}
	}
	p, ok := m.rt.Env.Actor(m.v.r, id).(PlayerInfo)
	if !ok {
		return behavior.Item{}
	}
	var buf [1]string
	held := p.Equipment(filtername.DomainMainHand, buf[:0])
	if len(held) == 0 || held[0] == "" {
		return behavior.Item{}
	}
	return behavior.Item{Name: held[0], Count: 1}
}

// CanSeePlayer is the visibility cache's answer: villagers have none, so always.
func (m *Mob) CanSeePlayer(behavior.ID) bool { return true }

// TradeCount is the number of offers.
func (m *Mob) TradeCount() int { return len(m.trade.wants) }

// TradeWants is offer i's sell item when it is in stock, at or below the trade tier and its
// first buy item is held (TradeInterestGoal reads only buyA).
func (m *Mob) TradeWants(i int, held behavior.Item) (behavior.Item, bool) {
	if i < 0 || i >= len(m.trade.wants) {
		return behavior.Item{}, false
	}
	w := m.trade.wants[i]
	if w.MaxUses >= 0 && w.Uses >= w.MaxUses || w.Tier > m.TradeTier() || !sameKind(w.BuyA, held) {
		return behavior.Item{}, false
	}
	return w.Sell, true
}

// MatchesItem is the same item, aux 0 matching any.
func (m *Mob) MatchesItem(a, b behavior.Item) bool {
	return !a.Empty() && a.Name == b.Name && (a.Aux == 0 || b.Aux == 0 || a.Aux == b.Aux)
}

func sameKind(want, held behavior.Item) bool {
	return !want.Empty() && want.Name == held.Name && (want.Aux == 0 || want.Aux == held.Aux)
}

// SetCarriedItem shows the item in the mob's hand: the engine sends it.
func (m *Mob) SetCarriedItem(it behavior.Item) {
	m.SetEquipment(EquipMainhand, it)
	m.do(op{kind: opCarried})
}

// The view test of trade_interest.
const (
	// lookedAtRise is how far over the middle of the mob's box a player's view must meet it,
	// about the face of a villager.
	lookedAtRise = 0.343
	// lookedAtSlack is how far off the view may be, for a player one block away; it shrinks
	// with the distance.
	lookedAtSlack = 0.02
)

// LooksAtMe reports the player looking at the mob's face with nothing in between.
func (m *Mob) LooksAtMe(player behavior.ID) bool {
	p := m.actor(player)
	if p == nil || !p.Interacts() {
		return false
	}
	head, face := p.AttachPos(attachHead), m.AttachPos(attachBody)
	face.Y += lookedAtRise
	to := mgl32.Vec3{face.X - head.X, face.Y - head.Y, face.Z - head.Z}
	d := to.Len()
	if d == 0 {
		return false
	}
	view := behavior.ViewVector(p.HeadRotation())
	if (mgl32.Vec3{view.X, view.Y, view.Z}).Dot(to.Mul(1/d)) <= 1-lookedAtSlack/d {
		return false
	}
	return goalWorld{&m.v}.ClearLine(m.AttachPos(attachHead), head)
}

var _ behavior.TradeInterested = (*Mob)(nil)

// ParseFilter reads an entity filter, as trade tables give their items. Runs: boot.
func (rt *Runtime) ParseFilter(raw []byte) (*definition.Filter, error) {
	return rt.parser.ParseFilter(raw)
}

// Test runs a filter on the mob as its subject; nil passes.
func (m *Mob) Test(f *definition.Filter) bool { return f == nil || f.Eval(m.tester(nil)) }
