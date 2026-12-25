package player

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/mob/villager"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/game/trade"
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
		kept := m.trades.Offers
		kept.Path = ""
		n.persisting = &kept
	}
	keys := cureData()
	copyIntData(m.m, n.m, keys[:])
	if villager.Cures(m.m.Type()) {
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
	o.trades = &villagerTrades{Offers: *t, levelPlayer: behavior.NoID}
}

// cureDiscounts runs once the cured villager's trade table is known: its cured discount, then
// the nearby discount for every villager_v2 within 16 blocks, itself included.
func (o *Mob) cureDiscounts() {
	o.cured = false
	if cfg := o.m.TradeTable(); cfg != nil {
		setDiscounts(o.m, discounts(o.m).Cured(cfg))
	}
	r := o.entity.Region()
	if r == nil {
		return
	}
	at := o.entity.Position()
	for _, e := range r.AppendEntitiesIn(nil, at[0]-villager.CureNearby, at[2]-villager.CureNearby, at[0]+villager.CureNearby, at[2]+villager.CureNearby) {
		v, ok := e.Owner().(*Mob)
		if !ok || v.gone || v.m.Type() != entityname.VillagerV2 {
			continue
		}
		if !villager.NearCure(at[1], e.Position()[1]) {
			continue
		}
		if cfg := v.m.TradeTable(); cfg != nil {
			nearbyCuredDiscount(v.m, cfg, r.CurrentTick())
		}
	}
}

// discounts are the cured discounts the mob has.
func discounts(m *mob.Mob) villager.Discounts {
	low, _ := m.IntData(mob.DataLowCuredDiscount)
	high, _ := m.IntData(mob.DataHighCuredDiscount)
	return villager.Discounts{Low: low, High: high}
}

// setDiscounts gives the mob the cured discounts.
func setDiscounts(m *mob.Mob, d villager.Discounts) {
	m.SetIntData(mob.DataLowCuredDiscount, d.Low)
	m.SetIntData(mob.DataHighCuredDiscount, d.High)
}

// nearbyCuredDiscount gives a villager near a cure its discount: the legacy price formula has one of its
// own, stamped with when it runs out, and the current one uses the low tiers'.
func nearbyCuredDiscount(m *mob.Mob, cfg *state.EconomyTradeTableConfig, now int64) {
	if !cfg.UseLegacyPriceFormula {
		m.SetIntData(mob.DataLowCuredDiscount, discounts(m).Nearby(cfg).Low)
		return
	}
	had, _ := m.IntData(mob.DataNearbyCuredDiscount)
	nearby, until := villager.NearbyLegacy(had, cfg, now)
	m.SetIntData(mob.DataNearbyCuredDiscount, nearby)
	m.SetIntData(mob.DataNearbyCuredStamp, until)
}

// curedPrice is the cured discounts' part of an offer's price.
func (o *Mob) curedPrice(off *trade.Offer) int32 {
	cfg := o.m.TradeTable()
	if cfg == nil {
		return 0
	}
	return discounts(o.m).Price(cfg, off.MultA)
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
