// Package zombie is what the zombies have from their own class: the kind each one is told apart by,
// the egg one that rides a chicken leaves, and the random bonus one that the world spawns may get, as
// BDS 1.26.70 has them. A zombie villager is of the class and gets no bonus. BDS has no leader or
// reinforcement bonus. Breaking doors is a component other mobs have too, so it is not here.
//
// API: internal (one mob's own numbers; actor/mob is the way to a zombie).
package zombie

import (
	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
)

// The kinds of zombie that actor data (aux value) tells apart; the others built on it have 0.
const (
	// Villager is a zombie villager's kind.
	Villager = 1
	// Husk is a husk's kind.
	Husk = 2
	// Pigman is a zombified piglin's kind.
	Pigman = 3
	// Drowned is a drowned's kind.
	Drowned = 4
	// Frostbite is a frostbite's kind.
	Frostbite = 5
)

const (
	// PigmanCallReach is how far beyond a hurt zombified piglin's box the others that turn on whoever
	// hurt it are looked for.
	PigmanCallReach = 12
	// PigmanSoundDelay is how many ticks at most each of them waits before it growls.
	PigmanSoundDelay = 40
)

// Leaves reports whether a zombie on the mount (its entity type) leaves the item where it lies: one
// that rides a chicken never picks up an egg.
func Leaves(item, mount string) bool {
	return item == itemname.Egg && mount == entityname.Chicken
}

const (
	// BonusName is the name of the spawn bonus's modifiers.
	BonusName = "RandomSpawnBonus"
	// BonusKnockback is the most knockback resistance the bonus adds.
	BonusKnockback = 0.05
	// BonusRange scales the roll for a longer follow range.
	BonusRange = 1.5

	// bonusRangeFrom is what that roll must be above to count.
	bonusRangeFrom = 1.0
)

// bonusID is the ID of the bonus's modifiers, one on each attribute.
var bonusID = attribute.MustUUID("C30FCD33-1E56-46A0-B46E-D73DDF6972FD")

// BonusID is the ID of the spawn bonus's modifiers.
func BonusID() attribute.UUID { return bonusID }

// Bonus draws a spawned zombie's bonus from rnd: a little knockback resistance, and now and then (far)
// a follow range more than doubled. Both are saved with the zombie.
func Bonus(rnd behavior.Random) (knockback, follow attribute.Modifier, far bool) {
	knockback = bonus(rnd.NextFloat()*BonusKnockback, attribute.OperationAdd)
	follow = bonus(rnd.NextFloat()*BonusRange, attribute.OperationMultiplyTotal)
	return knockback, follow, follow.Amount > bonusRangeFrom
}

// bonus is a modifier of the spawn bonus.
func bonus(amount float32, op attribute.Operation) attribute.Modifier {
	return attribute.Modifier{
		ID: bonusID, Name: BonusName, Amount: amount, Operation: op, Operand: attribute.OperandValue, Saved: true,
	}
}
