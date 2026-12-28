// Package villager is what a villager's home life goes by: when it shelters, where it gets out of its
// bed, what a trip to a bed or a job site that fails shows, how far a bell warns, and the discounts it
// gives once it is cured, as BDS 1.26.60 has them. Its village is in game/village and its offers in
// game/trade.
//
// API: internal (one mob's own numbers; actor/mob is the way to a villager).
package villager

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/entityname"
)

const (
	// BellReach is how far a bell warns to the sides, in blocks past its own block.
	BellReach = 32
	// BellHeight is how far a bell warns up and down, in blocks past its own block.
	BellHeight = 12

	// failShows is how often a failed trip is shown, and failMost the count of failed trips in a row up
	// to which it is.
	failShows = 3
	failMost  = 2
	// nightDarken is the sky darkening from which a villager wants shelter.
	nightDarken = 4
	// shelterRain is the rain level above which the level counts as raining.
	shelterRain = 0.2
)

// Dark reports whether the sky, darkened by so much, sends a villager in.
func Dark(darkened int32) bool { return darkened >= nightDarken }

// Wet reports whether rain of the level sends a villager in.
func Wet(rain float32) bool { return rain > shelterRain }

// FailShows is how many times the fails'th failed trip in a row to the same place is shown there.
func FailShows(fails int32) int {
	if fails > failMost {
		return 0
	}
	return failShows
}

// FailSpot is where a failed trip to the block at p is shown: on its top.
func FailSpot(p behavior.Pos) behavior.Vec3 {
	return behavior.Vec3{X: float32(p.X) + 0.5, Y: float32(p.Y) + 1, Z: float32(p.Z) + 0.5}
}

// BodySpot is a random point over a mob at p with the width and height, where a claim is shown.
func BodySpot(p behavior.Vec3, width, height float32, rnd behavior.Random) behavior.Vec3 {
	x := p.X + rnd.NextFloat()*width*2 - width
	y := p.Y + rnd.NextFloat()*height + 1
	z := p.Z + rnd.NextFloat()*width*2 - width
	return behavior.Vec3{X: x, Y: y, Z: z}
}

// StandUpSpot is where a villager gets out of the bed at bed, whose direction state is direction: the
// free block next to either half nearest to from, where it lay down from.
func StandUpSpot(bed behavior.Pos, direction int32, from behavior.Vec3, free func(p behavior.Pos) bool) (spot behavior.Pos, found bool) {
	foot := bed
	switch direction & 3 {
	case 0:
		foot.Z--
	case 1:
		foot.X++
	case 2:
		foot.Z++
	case 3:
		foot.X--
	}
	var least float32
	for _, half := range [2]behavior.Pos{bed, foot} {
		for dx := int32(-1); dx <= 1; dx++ {
			for dz := int32(-1); dz <= 1; dz++ {
				p := behavior.Pos{X: half.X + dx, Y: half.Y, Z: half.Z + dz}
				if p == bed || p == foot || !free(p) {
					continue
				}
				fx, fz := float32(p.X)+0.5-from.X, float32(p.Z)+0.5-from.Z
				if d := fx*fx + fz*fz; !found || d < least {
					spot, least, found = p, d, true
				}
			}
		}
	}
	return spot, found
}

// BellBox is the box a bell in the block at p warns in.
func BellBox(p behavior.Pos) behavior.Box {
	x, y, z := float32(p.X), float32(p.Y), float32(p.Z)
	return behavior.Box{
		Min: behavior.Vec3{X: x - BellReach, Y: y - BellHeight, Z: z - BellReach},
		Max: behavior.Vec3{X: x + BellReach + 1, Y: y + BellHeight + 1, Z: z + BellReach + 1},
	}
}

// What a cure does to prices.
const (
	// CureNearby is how far, on each axis, a cure reaches the villagers around it, in blocks.
	CureNearby = 16

	// nearbyLasts is how many ticks the nearby discount of the legacy price formula lasts, a day.
	nearbyLasts = 24000
	// highWeight is how many times the high tier discount counts in a price.
	highWeight = 5
)

// Discounts are the discounts a villager gives for being cured, both 0 or less.
type Discounts struct {
	// Low is the low tiers' discount, High the high tiers'.
	Low, High int32
}

// Cures reports whether a mob of the type that turns into another cures it: a zombie villager.
func Cures(typ string) bool {
	return typ == entityname.ZombieVillager || typ == entityname.ZombieVillagerV2
}

// NearCure reports whether a mob at p is near enough to a cure at the place to get the nearby discount:
// no further off than CureNearby on each axis.
func NearCure(cure, p mgl32.Vec3) bool {
	for i, c := range cure {
		if p[i] < c-CureNearby || p[i] > c+CureNearby {
			return false
		}
	}
	return true
}

// Cured is what the discounts are once their villager is cured: more by the table's cured discount.
func (d Discounts) Cured(cfg *state.EconomyTradeTableConfig) Discounts {
	return Discounts{Low: d.Low + cfg.CuredDiscount.Min, High: d.High + cfg.CuredDiscount.Max}.within(cfg)
}

// Nearby is what the discounts of a villager near a cure are with the current price formula: the low
// one is the table's cured and nearby discounts whatever it was.
func (d Discounts) Nearby(cfg *state.EconomyTradeTableConfig) Discounts {
	d.Low = clamp(cfg.CuredDiscount.Min+cfg.NearbyCuredDiscount, cfg.MaxCuredDiscount.Min)
	return d
}

// NearbyLegacy is what the nearby discount of the legacy price formula, had so far, becomes near a cure in
// the tick, and the tick it runs out.
func NearbyLegacy(had int32, cfg *state.EconomyTradeTableConfig, tick int64) (discount, until int32) {
	return max(had+cfg.NearbyCuredDiscount, cfg.MaxNearbyCuredDiscount), int32(tick + nearbyLasts) //nolint:gosec // BDS keeps it as an int
}

// Price is the discounts' part of the price of an offer with the price multiplier.
func (d Discounts) Price(cfg *state.EconomyTradeTableConfig, multiplier float32) int32 {
	d = d.within(cfg)
	return int32(float32(d.Low+highWeight*d.High) * multiplier)
}

// within keeps the discounts within the table's most.
func (d Discounts) within(cfg *state.EconomyTradeTableConfig) Discounts {
	return Discounts{Low: clamp(d.Low, cfg.MaxCuredDiscount.Min), High: clamp(d.High, cfg.MaxCuredDiscount.Max)}
}

// clamp keeps a discount between its most (a negative number) and 0.
func clamp(v, most int32) int32 {
	if v > 0 {
		return 0
	}
	return max(v, most)
}
