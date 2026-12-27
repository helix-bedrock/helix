package trade

import (
	"math"

	"github.com/helix-bedrock/helix/game/item"
)

// Hero of the Village's discount, as a share of the base price.
const (
	// heroBase is the share at the effect's first level.
	heroBase = 0.3
	// heroPerLevel is what each further level adds.
	heroPerLevel = 0.0625
)

// What a trade gives besides its item.
const (
	// OrbsBase and OrbsRandom are the experience of a trade: OrbsBase + random(OrbsRandom);
	// LevelUpOrbs is added when the trader reaches a new tier.
	OrbsBase    = 3
	OrbsRandom  = 4
	LevelUpOrbs = 5
	// LevelUpTicks is how long after a new tier, and with nobody trading, the trader gets
	// its reward, LevelUpRegeneration how many ticks of Regeneration that is.
	LevelUpTicks        = 10
	LevelUpRegeneration = 200
)

// Offer is one trade a trader offers.
type Offer struct {
	// BuyA and BuyB are what it asks for, BuyB empty for nothing; Sell is what it gives. BuyA's
	// count is the price it was last given.
	BuyA, BuyB, Sell item.Stack
	// BaseA and BaseB are the counts of BuyA and BuyB before prices.
	BaseA, BaseB int32
	// Uses is how often it was traded since the last restock, MaxUses how often it can be.
	Uses, MaxUses int32
	// Tier is the trader's level it opens at, from 0.
	Tier int32
	// TraderExp is the experience the trader gets from a trade.
	TraderExp int32
	// Demand is how much its use before the last restocks raised its price.
	Demand int32
	// RewardExp is set when the player gets experience.
	RewardExp bool
	// MultA and MultB are how much demand and discounts move the price of BuyA and BuyB.
	MultA, MultB float32
	// NetID is the ID clients name the offer by; not saved.
	NetID int32
}

// Offers are all the trades of one trader.
type Offers struct {
	// List holds them in the order the client shows.
	List []Offer
	// TierExp is the experience each tier opens at.
	TierExp []int32
	// Riches is how many emeralds the trader took.
	Riches int32
	// Path is the trade table they were made from, empty when that is not known.
	Path string
}

// TierFor is the last tier whose experience the trader has reached.
func (o *Offers) TierFor(exp int32) int32 {
	tier := int32(0)
	for i, need := range o.TierExp {
		if exp >= need {
			tier = int32(i) //nolint:gosec // few tiers
		}
	}
	return tier
}

// Restock makes every offer free to use again: demand follows how much of each was used, uses
// go back to 0 and the price follows the demand.
func (o *Offers) Restock() {
	for i := range o.List {
		off := &o.List[i]
		off.Demand = max(0, off.Demand+off.Uses-(off.MaxUses-off.Uses))
		off.Uses = 0
		off.BuyA.Count = uint8(min(max(off.BaseA+off.demandPrice(), 1), math.MaxUint8)) //nolint:gosec // bounded
	}
}

// demandPrice is what demand adds to the base price.
func (off *Offer) demandPrice() int32 {
	return max(0, int32(math.Floor(float64(float32(off.BaseA)*float32(off.Demand)*off.MultA))))
}

// HeroDiscount is what Hero of the Village with the amplifier changes the price by, a negative
// number.
func (off *Offer) HeroDiscount(amplifier int32) int32 {
	return -max(1, int32(math.Floor(float64(float32(off.BaseA)*(heroBase+heroPerLevel*float32(amplifier))))))
}

// Price is BuyA's count with demand and the discounts (negative numbers) of the player it is
// for: at least 1 and at most a stack.
func (off *Offer) Price(discounts, stack int32) uint8 {
	return uint8(min(max(off.demandPrice()+off.BaseA+discounts, 1), stack)) //nolint:gosec // bounded
}

// Discounted reports whether the player the offer was last priced for pays less than its base
// price. Only the first item's price ever changes.
func (off *Offer) Discounted() bool { return off.BaseA > int32(off.BuyA.Count) }
