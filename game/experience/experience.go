// Package experience is the arithmetic of experience, as BDS 1.26.70: the orbs an amount splits into, the
// price of levels and the sound of reaching one.
//
// API: advanced (may change with Minecraft versions).
package experience

import (
	"iter"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

const (
	// MaxLevel is the most the level attribute holds.
	MaxLevel = 24791
	// ClockStep is what a tick adds to the clock an orb looks for players by.
	ClockStep = 2
	// SeekGrace is how far that clock must be past the last look.
	SeekGrace = 20
	// SeekSpread is the most it must be further by the orb's unique ID, so that the orbs of one
	// drop look at different times.
	SeekSpread = 100
	// PullScale scales the way to the middle of the player's box. Of that only how far it is
	// sideways counts: touching at pullTouch, pulled at pullStrength times (1-distance) squared.
	PullScale    = 0.125
	pullTouch    = 0.225
	pullStrength = 0.1
	// splitAbove is the amount past which experience makes splitParts
	// equal orbs and one of what is left, instead of the size table.
	splitAbove = 12000
	splitParts = 12
	splitBy    = 13
	// SoundEvery is every how many levels one is heard, loudest from
	// soundLoudest on.
	SoundEvery = 5
	// SoundGap is the ticks between two of them.
	SoundGap     = 100
	soundLoudest = 31
	soundMax     = 12582911
	soundScale   = 0.75 * 16777215 / 30
)

// orbSizes are the values experience splits into, largest first: an amount above
// a size's limit makes an orb of that size.
var orbSizes = [...]struct{ above, value int32 }{
	{2476, 2477}, {1236, 1237}, {616, 617}, {306, 307}, {148, 149}, {72, 73}, {36, 37}, {16, 17}, {6, 7}, {2, 3},
}

// OrbSize is the value of the next orb of an amount.
func OrbSize(amount int32) int32 {
	for _, s := range orbSizes {
		if amount > s.above {
			return s.value
		}
	}
	return 1
}

// Orbs gives the value of each orb an amount makes.
func Orbs(amount int32) iter.Seq[int32] {
	return func(yield func(int32) bool) {
		if amount > splitAbove {
			part := amount / splitBy
			for range splitParts {
				if !yield(part) {
					return
				}
			}
			yield(amount - splitParts*part)
			return
		}
		for amount > 0 {
			v := OrbSize(amount)
			if !yield(v) {
				return
			}
			amount -= v
		}
	}
}

// ForLevel is the experience BDS asks for the next level.
func ForLevel(level int32) int32 {
	switch level / 15 {
	case 0:
		return 2*level + 7
	case 1:
		return 5*level - 38
	}
	return 9*level - 158
}

// Gain is BDS's level sum: what is left over from a level counts at the
// next level's price. reached runs for each level reached.
func Gain(level int32, progress float32, amount int32, reached func(level int32)) (int32, float32) {
	next := ForLevel(level)
	progress += float32(amount) / float32(next)
	for progress >= 1 {
		progress--
		level++
		reached(level)
		after := ForLevel(level)
		progress = progress * float32(next) / float32(after)
		next = after
	}
	return level, progress
}

// SoundData is how loud reaching a level sounds.
func SoundData(level int32) int32 {
	if level < soundLoudest {
		return int32(float32(level) * soundScale)
	}
	return soundMax
}

// SeekDue reports whether it is time for an orb that has lived for ticks to look for a player again
// after its look at last, and what its clock says.
func SeekDue(ticks, last int32, uniqueID int64) (now int32, due bool) {
	now = ClockStep*ticks - 1
	spread := int32(uint64(uniqueID) % SeekSpread) //nolint:gosec // below SeekSpread; BDS takes the ID as unsigned
	return now, now-last > SeekGrace+spread
}

// Pull is what an orb gains in speed toward the player it follows, d away. One that touches the
// player moves by it instead.
func Pull(d mgl32.Vec3) (by mgl32.Vec3, touching bool) {
	d = d.Mul(PullScale)
	dist := mgl32.Vec2{d[0], d[2]}.Len()
	if dist <= pullTouch {
		return d, true
	}
	if f := 1 - dist; f > 0 {
		return d.Mul(1 / dist).Mul(f * f * pullStrength), false
	}
	return mgl32.Vec3{}, false
}

// Total is all the experience a level and the progress to the next stand for, at most
// math.MaxInt32.
func Total(level int32, progress float32) int32 {
	var total int64
	for l := range level {
		total += int64(ForLevel(l))
	}
	// Rounded: progress is a float32 share of the level, so 9 of 21 reads back as 8.99999.
	total += int64(math.Round(float64(progress * float32(ForLevel(level)))))
	return int32(min(total, math.MaxInt32))
}

// LevelOf is the level and the progress to the next that total experience, at least 0, stands for.
func LevelOf(total int32) (level int32, progress float32) {
	total = max(total, 0)
	for total >= ForLevel(level) && level < MaxLevel {
		total -= ForLevel(level)
		level++
	}
	return level, float32(total) / float32(ForLevel(level))
}
