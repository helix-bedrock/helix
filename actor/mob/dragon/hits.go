package dragon

import "github.com/helix-bedrock/entity/behavior"

// Its hits and its death.
const (
	// WingDamage is what a wing that touches something deals.
	WingDamage = 5
	// HeadDamage is what its head and neck deal.
	HeadDamage = 10
	// MinDamage is the least damage it notices.
	MinDamage = 0.01
	// bodyWhole is the damage of a hit it takes whole, and bodyShare the share of all of it that comes
	// on top.
	bodyWhole = 1
	bodyShare = 0.25
	// CrystalHit is what losing the crystal it heals from does to its head, and BlameReach how far from
	// a crystal nobody broke the player it blames may be.
	CrystalHit = 10
	BlameReach = 50
	// DeathTicks is how long its death lasts.
	DeathTicks = 200
	// DeathSoundAt is the death tick its death sound plays on.
	DeathSoundAt = 2

	// wingGrowSide and wingGrowUp grow a wing's box into the box it hits in, which lies wingDrop
	// lower.
	wingGrowSide, wingGrowUp = 4, 2
	wingDrop                 = 2
	// headGrow grows the head and neck boxes into the box they bite in.
	headGrow = 1
	// sitShare is the share of its health that, taken while it sits, sends it off.
	sitShare = 0.25
)

// Hit is what a hit of amount on a part deals: all of it on the head and neck, a quarter and up to one
// point more elsewhere.
func Hit(part Part, amount float32) float32 {
	if part < PartBody {
		return amount
	}
	return min(amount, bodyWhole) + amount*bodyShare
}

// grown is the box grown to the sides, down and up.
func grown(b behavior.Box, side, down, up float32) behavior.Box {
	b.Min.X, b.Min.Y, b.Min.Z = b.Min.X-side, b.Min.Y-down, b.Min.Z-side
	b.Max.X, b.Max.Y, b.Max.Z = b.Max.X+side, b.Max.Y+up, b.Max.Z+side
	return b
}

// WingReach is the box in which a wing's box hits what is there.
func WingReach(wing behavior.Box) behavior.Box {
	return grown(wing, wingGrowSide, wingGrowUp+wingDrop, wingGrowUp-wingDrop)
}

// BiteReach is the box in which the box of its head or neck bites.
func BiteReach(part behavior.Box) behavior.Box { return grown(part, headGrow, headGrow, headGrow) }

// TakesOff reports whether the damage taken since it sat down sends one of the maximum health off.
func TakesOff(damage, most float32) bool { return damage > most*sitShare }

// The end crystals that heal it.
const (
	// CrystalChance is the 1 in n chance each tick to look for a crystal.
	CrystalChance = 10
	// HealEvery is how often a crystal heals it by one, in ticks.
	HealEvery = 10
	// CrystalsKnown is how many crystals on the pillars its flight goes by. BDS 1.26.70 never counts
	// them for it: with all ten standing it circles on the inner rings and lands as often as with none.
	CrystalsKnown = 0

	// crystalReach grows its box into the box it looks in; a crystal must be nearer than it too.
	crystalReach = 32
	// crystalAbout is how far around where the crystal stood it is looked for.
	crystalAbout = 1
)

// Crystal is an end crystal as the dragon sees it.
type Crystal struct {
	ID  behavior.ID
	Pos behavior.Vec3
}

// CrystalBox is where a crystal that stands at p is looked for.
func CrystalBox(p behavior.Vec3) behavior.Box {
	return grown(behavior.Box{Min: p, Max: p}, crystalAbout, crystalAbout, crystalAbout)
}

// SearchBox is where a dragon with the box looks for a crystal.
func SearchBox(b behavior.Box) behavior.Box {
	return grown(b, crystalReach, crystalReach, crystalReach)
}

// Nearest is the crystal nearest to p that is near enough to heal; false for none.
func Nearest(all []Crystal, p behavior.Vec3) (near Crystal, ok bool) {
	least := float32(crystalReach * crystalReach)
	for _, c := range all {
		dx, dy, dz := c.Pos.X-p.X, c.Pos.Y-p.Y, c.Pos.Z-p.Z
		if s := dx*dx + dy*dy + dz*dz; s < least {
			near, ok, least = c, true, s
		}
	}
	return near, ok
}

// Its experience while it dies, matching BDS: from past burstFrom ticks of its death, every burstEvery
// ticks it drops burstShare of it, and lastShare as it leaves; ten drops and the last make up the whole.
const (
	burstFrom  = 150
	burstEvery = 5
	burstShare = 0.08
	lastShare  = 0.2
)

// BurstDue reports whether a dragon dead for t ticks drops experience then.
func BurstDue(t int32) bool { return t > burstFrom && t%burstEvery == 0 }

// Burst is one burst's part of its experience.
func Burst(total int32) int32 { return int32(float32(total) * burstShare) }

// LastBurst is the part that comes as it leaves.
func LastBurst(total int32) int32 { return int32(float32(total) * lastShare) }
