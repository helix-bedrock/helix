package trade

import (
	"strconv"

	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/nbtnum"
)

// NBT is the tag of the offers and each tier's experience, as saved, or as sent to clients
// (network), which also has the IDs.
func (o *Offers) NBT(network bool) map[string]any {
	recipes := make([]any, 0, len(o.List))
	for _, off := range o.List {
		m := map[string]any{
			keyBuyA: off.BuyA.NBT(0, false), keySell: off.Sell.NBT(0, false),
			keyTier: off.Tier, keyUses: off.Uses, keyMaxUses: off.MaxUses, keyTraderExp: off.TraderExp,
			keyRewardExp: nbtnum.Bool(off.RewardExp), keyDemand: off.Demand, keyCountA: off.BaseA, keyCountB: off.BaseB,
			keyMultiplierA: off.MultA, keyMultiplierB: off.MultB,
		}
		if !off.BuyB.Empty() {
			m[keyBuyB] = off.BuyB.NBT(0, false)
		}
		if network {
			m[keyNetID] = off.NetID
		}
		recipes = append(recipes, m)
	}
	tiers := make([]any, 0, len(o.TierExp))
	for i, e := range o.TierExp {
		tiers = append(tiers, map[string]any{strconv.Itoa(i): e})
	}
	return map[string]any{keyRecipes: recipes, keyTierExp: tiers}
}

// FromNBT reads the tag NBT made. nextID numbers the offers for the clients. Riches and Path are
// saved apart from the offers and stay empty.
func FromNBT(tag map[string]any, nextID func() int32) Offers {
	var o Offers
	recipes, _ := tag[keyRecipes].([]any)
	for _, raw := range recipes {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		off := Offer{NetID: nextID()}
		off.BuyA = item.FromNBT(compound(m[keyBuyA]))
		off.BuyB = item.FromNBT(compound(m[keyBuyB]))
		off.Sell = item.FromNBT(compound(m[keySell]))
		off.Tier, _ = m[keyTier].(int32)
		off.Uses, _ = m[keyUses].(int32)
		off.MaxUses, _ = m[keyMaxUses].(int32)
		off.TraderExp, _ = m[keyTraderExp].(int32)
		off.Demand, _ = m[keyDemand].(int32)
		off.BaseA, _ = m[keyCountA].(int32)
		off.BaseB, _ = m[keyCountB].(int32)
		off.MultA, _ = m[keyMultiplierA].(float32)
		off.MultB, _ = m[keyMultiplierB].(float32)
		reward, _ := m[keyRewardExp].(uint8)
		off.RewardExp = reward != 0
		if off.BuyA.Empty() || off.Sell.Empty() {
			continue
		}
		if off.BaseA == 0 {
			off.BaseA = int32(off.BuyA.Count)
		}
		o.List = append(o.List, off)
	}
	tiers, _ := tag[keyTierExp].([]any)
	for i, raw := range tiers {
		if m, ok := raw.(map[string]any); ok {
			v, _ := m[strconv.Itoa(i)].(int32)
			o.TierExp = append(o.TierExp, v)
		}
	}
	return o
}

// compound is v as a compound tag, nil if it is none.
func compound(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// The keys of an offer, as saved and as sent.
const (
	// keyBuyA is the first item it asks for.
	keyBuyA = "buyA"
	// keyBuyB is the second item it asks for.
	keyBuyB = "buyB"
	// keySell is what it gives.
	keySell = "sell"
	// keyTier is the level it opens at.
	keyTier = "tier"
	// keyUses is how often it was used since the last restock.
	keyUses = "uses"
	// keyMaxUses is how often it can be used.
	keyMaxUses = "maxUses"
	// keyTraderExp is the experience the trader gets.
	keyTraderExp = "traderExp"
	// keyRewardExp is set when the player gets experience.
	keyRewardExp = "rewardExp"
	// keyDemand is how much its price rises with use.
	keyDemand = "demand"
	// keyCountA is the base count of the first item.
	keyCountA = "buyCountA"
	// keyCountB is the base count of the second item.
	keyCountB = "buyCountB"
	// keyMultiplierA is how much the first item's price moves.
	keyMultiplierA = "priceMultiplierA"
	// keyMultiplierB is how much the second item's price moves.
	keyMultiplierB = "priceMultiplierB"
	// keyNetID is the ID clients name the offer by; not saved.
	keyNetID = "netId"
	// keyRecipes is the list of the offers.
	keyRecipes = "Recipes"
	// keyTierExp is the list of the experience each tier opens at, each under its number.
	keyTierExp = "TierExpRequirements"
)
