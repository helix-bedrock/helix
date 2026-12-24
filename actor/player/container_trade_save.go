package player

import (
	"strconv"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/nbtnum"
)

// offersTag is MerchantRecipeList's tag: the recipes and each tier's experience.
func (o *Mob) offersTag(network bool) map[string]any { return offersTagOf(o.trades, network) }

// offersTagOf is offersTag for any offer list.
func offersTagOf(t *villagerTrades, network bool) map[string]any {
	recipes := make([]any, 0, len(t.offers))
	for _, off := range t.offers {
		m := map[string]any{
			tradeKeyBuyA: off.buyA.NBT(0, false), tradeKeySell: off.sell.NBT(0, false),
			tradeKeyOfferTier: off.tier, tradeKeyUses: off.uses, tradeKeyMaxUses: off.maxUses, tradeKeyTraderExp: off.traderExp,
			tradeKeyRewardExp: nbtnum.Bool(off.rewardExp), tradeKeyDemand: off.dem, tradeKeyCountA: off.baseA, tradeKeyCountB: off.baseB,
			tradeKeyMultiplierA: off.multA, tradeKeyMultiplierB: off.multB,
		}
		if !off.buyB.Empty() {
			m[tradeKeyBuyB] = off.buyB.NBT(0, false)
		}
		if network {
			m[tradeKeyNetID] = off.netID
		}
		recipes = append(recipes, m)
	}
	tiers := make([]any, 0, len(t.tierExp))
	for i, e := range t.tierExp {
		tiers = append(tiers, map[string]any{strconv.Itoa(i): e})
	}
	return map[string]any{tradeKeyRecipes: recipes, tradeKeyTierExp: tiers}
}

// saveTrades writes the trade component and the trade data as BDS saves them.
func (o *Mob) saveTrades(data map[string]any) {
	if tier := o.m.TradeTier(); tier != 0 || o.trades != nil {
		data[tradeKeyTier] = tier
		data[tradeKeyExp] = o.m.TradeExperience()
	}
	if p := o.persisting; p != nil {
		data[tradeKeyPersisting] = offersTagOf(p, false)
		data[tradeKeyPersistRich] = p.riches
	}
	if o.trades == nil {
		return
	}
	o.saveCured(data)
	data[tradeKeyOffers] = o.offersTag(false)
	data[tradeKeyRiches] = o.trades.riches
	if o.m.Resupplying() {
		data[tradeKeyResupplied] = nbtnum.Bool(o.trades.resupplied)
	} else {
		delete(data, tradeKeyResupplied)
	}
	data[tradeKeyTablePath] = o.trades.path
}

// loadTrades reads them back.
func (o *Mob) loadTrades(data map[string]any) {
	if v, ok := data[tradeKeyTier].(int32); ok {
		o.m.SetTradeTier(v)
	}
	if v, ok := data[tradeKeyExp].(int32); ok {
		o.m.SetTradeExperience(v)
	}
	if tag, ok := data[tradeKeyPersisting].(map[string]any); ok {
		o.persisting = o.readOffers(tag)
		o.persisting.riches, _ = data[tradeKeyPersistRich].(int32)
	}
	tag, ok := data[tradeKeyOffers].(map[string]any)
	if !ok {
		return
	}
	t := o.readOffers(tag)
	t.riches, _ = data[tradeKeyRiches].(int32)
	t.path, _ = data[tradeKeyTablePath].(string)
	resupplied, _ := data[tradeKeyResupplied].(uint8)
	t.resupplied = resupplied != 0
	o.trades = t
	o.loadCured(data)
	o.syncTradeWants()
}

// readOffers reads a MerchantRecipeList tag.
func (o *Mob) readOffers(tag map[string]any) *villagerTrades {
	t := &villagerTrades{levelPlayer: behavior.NoID}
	recipes, _ := tag[tradeKeyRecipes].([]any)
	for _, raw := range recipes {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		off := tradeOffer{netID: o.s.tradeIDs.Add(1)}
		off.buyA = item.FromNBT(asMap(m[tradeKeyBuyA]))
		off.buyB = item.FromNBT(asMap(m[tradeKeyBuyB]))
		off.sell = item.FromNBT(asMap(m[tradeKeySell]))
		off.tier, _ = m[tradeKeyOfferTier].(int32)
		off.uses, _ = m[tradeKeyUses].(int32)
		off.maxUses, _ = m[tradeKeyMaxUses].(int32)
		off.traderExp, _ = m[tradeKeyTraderExp].(int32)
		off.dem, _ = m[tradeKeyDemand].(int32)
		off.baseA, _ = m[tradeKeyCountA].(int32)
		off.baseB, _ = m[tradeKeyCountB].(int32)
		off.multA, _ = m[tradeKeyMultiplierA].(float32)
		off.multB, _ = m[tradeKeyMultiplierB].(float32)
		reward, _ := m[tradeKeyRewardExp].(uint8)
		off.rewardExp = reward != 0
		if off.buyA.Empty() || off.sell.Empty() {
			continue
		}
		if off.baseA == 0 {
			off.baseA = int32(off.buyA.Count)
		}
		t.offers = append(t.offers, off)
	}
	tiers, _ := tag[tradeKeyTierExp].([]any)
	for i, raw := range tiers {
		if m, ok := raw.(map[string]any); ok {
			v, _ := m[strconv.Itoa(i)].(int32)
			t.tierExp = append(t.tierExp, v)
		}
	}
	return t
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// The saved keys (EconomyTradeableComponent and Actor).
const (
	tradeKeyOffers    = "Offers"
	tradeKeyRecipes   = "Recipes"
	tradeKeyTierExp   = "TierExpRequirements"
	tradeKeyRiches    = "Riches"
	tradeKeyTablePath = "TradeTablePath"
	tradeKeyTier      = "TradeTier"
	tradeKeyExp       = "TradeExperience"
)

// The keys of an offer, as saved and as sent.
const (
	// tradeKeyBuyA is the first item it asks for.
	tradeKeyBuyA = "buyA"
	// tradeKeyBuyB is the second item it asks for.
	tradeKeyBuyB = "buyB"
	// tradeKeySell is what it gives.
	tradeKeySell = "sell"
	// tradeKeyOfferTier is the level it opens at.
	tradeKeyOfferTier = "tier"
	// tradeKeyUses is how often it was used since the last restock.
	tradeKeyUses = "uses"
	// tradeKeyMaxUses is how often it can be used.
	tradeKeyMaxUses = "maxUses"
	// tradeKeyTraderExp is the experience the trader gets.
	tradeKeyTraderExp = "traderExp"
	// tradeKeyRewardExp is set when the player gets experience.
	tradeKeyRewardExp = "rewardExp"
	// tradeKeyDemand is how much its price rises with use.
	tradeKeyDemand = "demand"
	// tradeKeyCountA is the base count of the first item.
	tradeKeyCountA = "buyCountA"
	// tradeKeyCountB is the base count of the second item.
	tradeKeyCountB = "buyCountB"
	// tradeKeyMultiplierA is how much the first item's price moves.
	tradeKeyMultiplierA = "priceMultiplierA"
	// tradeKeyMultiplierB is how much the second item's price moves.
	tradeKeyMultiplierB = "priceMultiplierB"
	// tradeKeyResupplied is set in a villager's save once its trade_resupply restocked, so
	// loading it does not restock again.
	tradeKeyResupplied = "HasResupplied"
	// tradeKeyNetID is the ID clients name the offer by; not saved.
	tradeKeyNetID = "netId"
)
