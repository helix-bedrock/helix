package container

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/effect"
)

// Beacons as BDS 1.26.60 runs them. Every 80 ticks the beacon counts the full layers of beacon
// base blocks under it (up to 4), checks its column is loaded and that no opaque block other than
// bedrock stops the beam, and gives the players in range its effects. Effects are chosen in its
// screen: the client pays one payment item with an action and consumes it.
const (
	// BeaconPayment is the payment's slot in the player's UI slots.
	BeaconPayment = 27
	// BeaconLayers is the most layers a pyramid counts.
	BeaconLayers = 4

	// beaconPrimaryTag is the saved field of the primary effect's ID, an int.
	beaconPrimaryTag = "primary"
	// beaconSecondTag is the saved field of the secondary effect's ID, an int.
	beaconSecondTag = "secondary"
	// beaconInterval is the ticks between two updates.
	beaconInterval = 80
	// beaconDurationBase is how many ticks the effects last with no layer.
	beaconDurationBase = 180
	// beaconDurationPerLevel is how many ticks each layer adds.
	beaconDurationPerLevel = 40
	// opaqueDampening is the light dampening of a block that stops the beam.
	opaqueDampening = 15
)

// beaconBases are the blocks a pyramid is built of.
var beaconBases = []string{
	blockname.IronBlock, blockname.GoldBlock, blockname.EmeraldBlock,
	blockname.DiamondBlock, blockname.NetheriteBlock,
}

// beaconPayments are the items the screen takes.
var beaconPayments = []string{
	itemname.IronIngot, itemname.GoldIngot, itemname.Emerald,
	itemname.Diamond, itemname.NetheriteIngot,
}

// beaconTiers are the effects each layer count opens.
var beaconTiers = [BeaconLayers][]int32{
	{effect.Speed, effect.Haste}, {effect.Resistance, effect.JumpBoost}, {effect.Strength}, {effect.Regeneration},
}

// beaconRanges are the reach of the effects by layers (BDS's 20, 30, 40, 50 plus one), in blocks.
var beaconRanges = [BeaconLayers]float32{21, 31, 41, 51}

// Beacon is the state and the rules of a beacon: its layers and its chosen effects. Runs: owner
// of its block.
type Beacon struct {
	// primary and secondary are the chosen effects, 0 for none.
	primary, secondary int32
	// levels is the full layers found at the last update.
	levels int32
	// best is the most levels found since the beacon was loaded, as BDS keeps it.
	best int32
	// timer is the ticks left until the next update.
	timer int32
}

// Load takes the chosen effects out of a saved compound.
func (b *Beacon) Load(saved map[string]any) {
	b.primary, _ = saved[beaconPrimaryTag].(int32)
	b.secondary, _ = saved[beaconSecondTag].(int32)
	delete(saved, beaconPrimaryTag)
	delete(saved, beaconSecondTag)
}

// Save writes the chosen effects as BDS does: two ints.
func (b *Beacon) Save(m map[string]any) {
	m[beaconPrimaryTag] = b.primary
	m[beaconSecondTag] = b.secondary
}

// Levels returns the full layers found at the last update.
func (b *Beacon) Levels() int32 { return b.levels }

// Effects returns the chosen effects, 0 for none.
func (b *Beacon) Effects() (primary, secondary int32) { return b.primary, b.secondary }

// Due counts a tick and reports whether the beacon updates in it: every 80th.
func (b *Beacon) Due() bool {
	b.timer--
	if b.timer > 0 {
		return false
	}
	b.timer = beaconInterval
	return true
}

// SetLevels takes the full layers an update found. switched says the beacon turned on or off
// by it, full that it has all its layers for the first time since it was loaded.
func (b *Beacon) SetLevels(levels int32) (switched, full bool) {
	switched = (b.levels > 0) != (levels > 0)
	full = levels == BeaconLayers && b.best < levels
	b.levels, b.best = levels, max(b.best, levels)
	return switched, full
}

// CountBeaconLayers counts the full layers of base blocks under a beacon, stopping at the first
// that is not. block gives the name of the block at an offset from the beacon, false for one
// that is not loaded; loaded is false when the count stopped at such a one, which BDS takes as off.
func CountBeaconLayers(block func(dx, dy, dz int) (name string, ok bool)) (levels int32, loaded bool) {
	for layer := 1; layer <= BeaconLayers; layer++ {
		for dx := -layer; dx <= layer; dx++ {
			for dz := -layer; dz <= layer; dz++ {
				name, ok := block(dx, -layer, dz)
				if !ok {
					return levels, false
				}
				if !slices.Contains(beaconBases, name) {
					return levels, true
				}
			}
		}
		levels++
	}
	return levels, true
}

// StopsBeam reports whether a block above a beacon stops its beam: an opaque one, by its light
// dampening, but bedrock.
func StopsBeam(name string, dampening uint8) bool {
	return dampening >= opaqueDampening && name != blockname.Bedrock
}

// IsBeaconPayment reports whether the screen takes an item as payment.
func IsBeaconPayment(name string) bool { return slices.Contains(beaconPayments, name) }

// available is BDS's check of an effect: it is in a tier the layers open.
func (b *Beacon) available(id int32) bool {
	for t := 0; t < int(b.levels) && t < BeaconLayers; t++ {
		if slices.Contains(beaconTiers[t], id) {
			return true
		}
	}
	return false
}

// beaconTier is BDS's tier of an effect: the layer count that opens it, -1 for one in no tier.
func beaconTier(id int32) int32 {
	for t := range beaconTiers {
		if slices.Contains(beaconTiers[t], id) {
			return int32(t) + 1 //nolint:gosec // at most 4
		}
	}
	return -1
}

// MayChoose reports whether a payment may name these effects: a primary BDS knows whose tier the
// layers reach, and a secondary, 0 for none, only with all four layers. BDS compares the effect's
// tier with the layers, so an effect in no tier passes and is only left unset by [Beacon.Choose].
func (b *Beacon) MayChoose(primary, secondary int32) bool {
	if primary <= 0 || primary > effect.Last || beaconTier(primary) > b.levels {
		return false
	}
	return secondary == 0 || b.levels == BeaconLayers && secondary > 0 && secondary <= effect.Last && beaconTier(secondary) <= b.levels
}

// Choose sets the effects of a passed payment that the layers open; 0 leaves one as it is.
func (b *Beacon) Choose(primary, secondary int32) {
	if primary > 0 && b.available(primary) {
		b.primary = primary
	}
	if secondary > 0 {
		b.setSecondary(secondary)
	}
}

// setSecondary is BDS's setting of the secondary: an effect the layers open is taken, then the
// secondary is kept only while the layers open it and it is regeneration or the primary.
func (b *Beacon) setSecondary(id int32) {
	if b.levels <= 0 {
		b.secondary = 0
		return
	}
	if b.available(id) {
		b.secondary = id
	}
	if !b.available(b.secondary) || !b.secondaryFits() {
		b.secondary = 0
	}
}

// secondaryFits reports whether the secondary is one a beacon can have: regeneration or the
// primary again.
func (b *Beacon) secondaryFits() bool {
	return b.secondary == effect.Regeneration || b.secondary == b.primary
}

// AppendGiven appends what the beacon gives a player in reach: the primary, and with four layers
// a secondary that is regeneration or the primary again, which then gives the primary at level II
// instead.
func (b *Beacon) AppendGiven(dst []effect.Instance) []effect.Instance {
	give := effect.Instance{Duration: beaconDurationBase + beaconDurationPerLevel*b.levels, Ambient: true}
	second := b.levels == BeaconLayers && b.available(b.secondary) && b.secondaryFits()
	if b.available(b.primary) {
		give.ID = b.primary
		if second && b.secondary == b.primary {
			give.Amplifier, second = 1, false
		}
		dst = append(dst, give)
	}
	if second {
		give.ID, give.Amplifier = b.secondary, 0
		dst = append(dst, give)
	}
	return dst
}

// Reach is how far across the effects reach, in blocks. The beacon must have a layer.
func (b *Beacon) Reach() float32 { return beaconRanges[max(min(b.levels, BeaconLayers), 1)-1] }

// InReach is BDS's test of a player at p for a beacon at at: within reach across, and above the
// beacon's floor less the reach, with no limit upwards.
func (b *Beacon) InReach(p, at mgl32.Vec3) bool {
	reach := b.Reach()
	return p[0] > at[0]-reach && p[0] < at[0]+reach && p[1] > at[1]-reach &&
		p[2] > at[2]-reach && p[2] < at[2]+reach
}
