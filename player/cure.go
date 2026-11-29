package player

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix/mob"
)

// What a transformation carries for trading, as BDS 1.26.60's transformation does after
// the new mob is made:
//
//   - keep_level copies the trade tier, the max tier and the trade experience (actor data
//     101-103);
//   - every transformation carries the offers: a mob kept as persisting offers moves them on,
//     and a trader with persist_trades gives its own; they go into the new mob's trade table,
//     or stay on the actor as persisting offers ("persistingOffers", "persistingRiches") when
//     it has none, as a zombie villager does;
//   - every transformation copies the cured discounts (actor data 114-117);
//   - a zombie villager (old or v2) that turns into anything gives the new mob the cured
//     discount, then every villager_v2 within 16 blocks the nearby one.
//
// Not done: the legacy trade_table component's tier and its conversion to economy trades
// (only the old minecraft:villager has it), BDS's tier fix-up on the new trade table after
// keep_level, the player found near the cure (an achievement), and the legacy formula's
// nearby discount running out.

// cureNearbyRadius is the box around a cured villager whose villagers get the nearby
// discount.
const cureNearbyRadius = 16

// The entities the cure reads.
const (
	zombieVillagerID   = "minecraft:zombie_villager"
	zombieVillagerV2ID = "minecraft:zombie_villager_v2"
	villagerV2ID       = "minecraft:villager_v2"
)

// The cured discounts' saved keys (EconomyTradeableComponent).
const (
	tradeKeyLowCured    = "LowTierCuredDiscount"
	tradeKeyHighCured   = "HighTierCuredDiscount"
	tradeKeyNearbyCured = "NearbyCuredDiscount"
	tradeKeyNearbyStamp = "NearbyCuredDiscountTimeStamp"
	tradeKeyPersisting  = "persistingOffers"
	tradeKeyPersistRich = "persistingRiches"
)

// cureData is the actor data every transformation copies, in the order of their saved keys.
func cureData() [4]int {
	return [4]int{mob.DataLowCuredDiscount, mob.DataHighCuredDiscount, mob.DataNearbyCuredDiscount, mob.DataNearbyCuredStamp}
}

// cureKeys are the cured discounts' saved keys.
func cureKeys() [4]string {
	return [4]string{tradeKeyLowCured, tradeKeyHighCured, tradeKeyNearbyCured, tradeKeyNearbyStamp}
}

// levelData is the actor data keep_level copies.
func levelData() [3]int {
	return [3]int{mob.DataTradeTier, mob.DataMaxTradeTier, mob.DataTradeExperience}
}

// passTrades carries the old mob's trading onto n. Runs before n is added.
func (m *Mob) passTrades(n *Mob, c state.TransformationConfig) {
	if c.KeepLevel {
		keys := levelData()
		copyIntData(m.m, n.m, keys[:])
	}
	switch {
	case m.persisting != nil:
		n.persisting = m.persisting
	case m.trades != nil && m.persistsTrades():
		t := &villagerTrades{offers: m.trades.offers, tierExp: m.trades.tierExp, riches: m.trades.riches, levelPlayer: behavior.NoID}
		n.persisting = t
	}
	keys := cureData()
	copyIntData(m.m, n.m, keys[:])
	if typ := m.m.Type(); typ == zombieVillagerID || typ == zombieVillagerV2ID {
		n.cured = true
	}
}

// persistsTrades reports the trade table's persist_trades.
func (m *Mob) persistsTrades() bool {
	cfg := m.m.TradeTable()
	return cfg != nil && cfg.PersistTrades
}

// copyIntData copies each key the old mob has.
func copyIntData(from, to *mob.Mob, keys []int) {
	for _, k := range keys {
		if v, ok := from.IntData(k); ok {
			to.SetIntData(k, v)
		}
	}
}

// adoptPersisting puts persisting offers into the mob's new trade table, keeping no table
// path so the table keeps them (BDS regenerates only for another saved table).
func (o *Mob) adoptPersisting() {
	t := o.persisting
	o.persisting = nil
	o.trades = &villagerTrades{offers: t.offers, tierExp: t.tierExp, riches: t.riches, levelPlayer: behavior.NoID}
}

// cureDiscounts runs once the cured villager's trade table is known: its cured discount, then
// the nearby discount for every villager_v2 within 16 blocks, itself included.
func (o *Mob) cureDiscounts() {
	o.cured = false
	if cfg := o.m.TradeTable(); cfg != nil {
		curedDiscount(o.m, cfg)
	}
	r := o.entity.Region()
	if r == nil {
		return
	}
	at := o.entity.Position()
	for _, e := range r.AppendEntitiesIn(nil, at[0]-cureNearbyRadius, at[2]-cureNearbyRadius, at[0]+cureNearbyRadius, at[2]+cureNearbyRadius) {
		v, ok := e.Owner().(*Mob)
		if !ok || v.gone || v.m.Type() != villagerV2ID {
			continue
		}
		if p := e.Position(); p[1] < at[1]-cureNearbyRadius || p[1] > at[1]+cureNearbyRadius {
			continue
		}
		if cfg := v.m.TradeTable(); cfg != nil {
			nearbyCuredDiscount(v.m, cfg, r.CurrentTick())
		}
	}
}

// curedDiscount adds the table's cured discount to the villager's, each tier no lower than
// its max_cured_discount and no higher than 0.
func curedDiscount(m *mob.Mob, cfg *state.EconomyTradeTableConfig) {
	low, _ := m.IntData(mob.DataLowCuredDiscount)
	high, _ := m.IntData(mob.DataHighCuredDiscount)
	m.SetIntData(mob.DataLowCuredDiscount, clampDiscount(low+cfg.CuredDiscount.Min, cfg.MaxCuredDiscount.Min))
	m.SetIntData(mob.DataHighCuredDiscount, clampDiscount(high+cfg.CuredDiscount.Max, cfg.MaxCuredDiscount.Max))
}

// nearbyCuredDiscount is a villager near a cure. With the current price formula BDS sets the
// low tier discount to the table's cured plus nearby discount (not adding to what it had);
// the legacy formula adds the nearby discount to its own and stamps when it runs out, a day
// from now.
func nearbyCuredDiscount(m *mob.Mob, cfg *state.EconomyTradeTableConfig, now int64) {
	if cfg.UseLegacyPriceFormula {
		cur, _ := m.IntData(mob.DataNearbyCuredDiscount)
		m.SetIntData(mob.DataNearbyCuredDiscount, max(cur+cfg.NearbyCuredDiscount, cfg.MaxNearbyCuredDiscount))
		m.SetIntData(mob.DataNearbyCuredStamp, int32(now+nearbyCuredTicks)) //nolint:gosec // BDS keeps it as an int
		return
	}
	m.SetIntData(mob.DataLowCuredDiscount, clampDiscount(cfg.CuredDiscount.Min+cfg.NearbyCuredDiscount, cfg.MaxCuredDiscount.Min))
}

// nearbyCuredTicks is how long the legacy nearby discount lasts.
const nearbyCuredTicks = 24000

// clampDiscount keeps a discount between its most (a negative number) and 0.
func clampDiscount(v, most int32) int32 {
	if v > 0 {
		return 0
	}
	return max(v, most)
}

// curedPrice is the cured discounts' part of an offer's price: the low tier discount plus five
// times the high tier one, each kept within the table's max_cured_discount, times the
// offer's price multiplier.
func (o *Mob) curedPrice(off *tradeOffer) int32 {
	cfg := o.m.TradeTable()
	if cfg == nil {
		return 0
	}
	low, _ := o.m.IntData(mob.DataLowCuredDiscount)
	high, _ := o.m.IntData(mob.DataHighCuredDiscount)
	low, high = clampDiscount(low, cfg.MaxCuredDiscount.Min), clampDiscount(high, cfg.MaxCuredDiscount.Max)
	return int32(float32(low+5*high) * off.multA)
}

// saveCured writes the cured discounts with the trade table, as BDS saves them.
func (o *Mob) saveCured(data map[string]any) {
	keys := cureData()
	for i, k := range cureKeys() {
		v, _ := o.m.IntData(keys[i])
		data[k] = v
	}
}

// loadCured reads them back.
func (o *Mob) loadCured(data map[string]any) {
	keys := cureData()
	for i, k := range cureKeys() {
		if v, ok := data[k].(int32); ok && v != 0 {
			o.m.SetIntData(keys[i], v)
		}
	}
}
