// Package guardian is a guardian's spikes and an elder guardian's curse, as BDS's guardian has
// them. An elder looks for players to curse every CurseEvery ticks: those within CurseRange with
// no mining fatigue, a weaker one than it gives, or little left of it.
//
// API: internal (one mob's own numbers; actor/mob is the way to a guardian).
package guardian

const (
	// SpikeDamage is what a mob that hits a guardian with its spikes out takes, as thorns.
	SpikeDamage = 2
	// FlagMoving is the moving flag: a guardian's spikes are in while it swims.
	FlagMoving = 34
	// FlopUp is the share of its jump a guardian on dry ground throws itself up by.
	FlopUp = 0.5
	// FlopSide is how far to a side it throws itself at most, in blocks a tick.
	FlopSide = 0.4

	// CurseEvery is how many ticks pass between an elder's looks for players.
	CurseEvery = 100
	// CurseRange is how far the curse reaches, in blocks.
	CurseRange = 50
	// CurseTicks is how many ticks of mining fatigue it gives.
	CurseTicks = 6000
	// CurseAmplifier is the amplifier of that mining fatigue.
	CurseAmplifier = 2
	// EventCurse is the actor event, sent about the cursed player, that shows the ghost.
	EventCurse = 35

	// curseRenew is how many ticks of the curse must be left for it not to be given again.
	curseRenew = 1200
)

// CurseDue reports whether the elder with the ID looks for players when it is age ticks old: each
// at its own tick of the round. Only the low half of the ID counts, which numbers the entities.
func CurseDue(id int64, age int32) bool {
	n := int64(int32(id)) % CurseEvery //nolint:gosec // the low half is wanted
	if n < 0 {
		n = -n
	}
	return (int64(age)+n)%CurseEvery == 0
}

// InRange reports whether a player whose squared distance is distSq is near enough to curse.
func InRange(distSq float32) bool { return distSq < CurseRange*CurseRange }

// Renews reports whether the curse would change a mining fatigue of the amplifier with left ticks
// to go, below 0 for one without end.
func Renews(amplifier, left int32) bool {
	return amplifier < CurseAmplifier || left >= 0 && left < curseRenew
}
