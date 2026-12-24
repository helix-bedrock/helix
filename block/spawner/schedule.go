package spawner

import (
	"math/rand/v2"

	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/world/cube"
)

// When a trial spawner does what, in ticks.
const (
	// scanInterval is the ticks between player scans.
	scanInterval = 20
	// ejectDelay is the ticks from a finished run to the reward being picked.
	ejectDelay = 40
	// ejectInterval is the ticks between two reward throws.
	ejectInterval = 30
)

// ScanTick reports the tick a spawner at pos looks for players: one tick in 20, offset
// by a hash of its position in wrapping 32-bit integers, as BDS.
func ScanTick(pos cube.Pos, now int64) bool {
	h := int32(pos[1]) ^ int32(pos[0])*3129871 ^ int32(pos[2])*116129781 //nolint:gosec // wraps as BDS's hash does
	h *= h*42317861 + 11
	return (now+int64(h))%scanInterval == 0
}

// PickDue reports the tick a finished run picks its reward: 40 ticks after it finished
// (the cooldown's start, end - cooldown).
func PickDue(now, end int64, cooldown int32) bool {
	return now >= end-int64(cooldown)+ejectDelay
}

// EjectDue reports a tick a reward is thrown on: every 30 ticks counted from the finish.
func EjectDue(now, end int64, cooldown int32) bool {
	return (now-(end-int64(cooldown)))%ejectInterval == 0
}

// MobWeight is the weight of a mob given none.
const MobWeight = 1

// Table is a loot table with a weight, as the reward list holds them.
type Table struct {
	// Name is the loot table path.
	Name string
	// Weight is its chance among the list's tables.
	Weight int32
}

// entryWeight is a weighted entry's weight, or missing without one: BDS counts a mob then as 1 and a
// loot table as 0.
func entryWeight(entry map[string]any, missing int32) int32 {
	if w, ok := nbtnum.IntAt(entry, KeyWeight); ok {
		return w
	}
	return missing
}

// PickTable picks a table by weight, "" from an empty list or one of tables that weigh nothing.
func PickTable(l []Table) string {
	i := PickWeight(len(l), func(i int) int32 { return l[i].Weight })
	if i < 0 {
		return ""
	}
	return l[i].Name
}

// PickWeight picks one of n entries by weight, as measured on BDS with weights a map maker may write:
// none (-1) when they add up to nothing, and the first when they add up to less.
func PickWeight(n int, weight func(i int) int32) int {
	var sum int32
	for i := range n {
		sum += weight(i)
	}
	switch {
	case sum == 0:
		return -1
	case sum < 0:
		return 0
	}
	left := rand.Int32N(sum) //nolint:gosec // gameplay randomness
	for i := range n {
		if left -= weight(i); left < 0 {
			return i
		}
	}
	return -1
}
