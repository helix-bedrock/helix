// Package evoker is an evoker's fang and who an evoker spares, as BDS 1.26.60 has them. A fang comes
// up, bites once what stands on it and goes; its life counts down from Life, the client's rise and
// particles run from it, and it bites when BiteAt ticks are left.
//
// API: internal (one mob's own numbers; actor/player's entity_evokerfang.go is the way to a fang).
package evoker

import (
	"slices"

	"github.com/helix-bedrock/entity/behavior"
)

const (
	// Width is how wide a fang is.
	Width = 1
	// Height is how high a fang is.
	Height = 0.8
	// Damage is what its bite deals.
	Damage = 6
	// Life is how many ticks a fang made without a life of its own lasts.
	Life = 22
	// BiteAt is how many ticks are left when it bites.
	BiteAt = 20

	// reach is how far past its sides a bite reaches.
	reach = 0.2
	// scan is how far past that wider entities are looked for.
	scan = 2

	// familyIllager is the family an evoker counts as its own.
	familyIllager = "illager"
)

// Fang is the life of a fang, in ticks left.
type Fang struct {
	// Left is how many ticks it has left.
	Left int32
}

// NewFang is a fang that lasts life ticks, or the usual time when that is 0 or less.
func NewFang(life int32) Fang {
	if life <= 0 {
		life = Life
	}
	return Fang{Left: life}
}

// Bites reports whether it bites this tick.
func (f Fang) Bites() bool { return f.Left == BiteAt }

// Tick counts a tick down, and reports whether the fang is still there after it.
func (f *Fang) Tick() bool {
	if f.Left <= 1 {
		return false
	}
	f.Left--
	return true
}

// Bite is the box a fang at p bites in.
func Bite(p behavior.Vec3) behavior.Box {
	const side = Width/2.0 + reach
	return behavior.Box{
		Min: behavior.Vec3{X: p.X - side, Y: p.Y, Z: p.Z - side},
		Max: behavior.Vec3{X: p.X + side, Y: p.Y + Height, Z: p.Z + side},
	}
}

// Scan is the box to look for entities in whose own box may touch the bite.
func Scan(bite behavior.Box) behavior.Box {
	bite.Min.X, bite.Min.Z, bite.Max.X, bite.Max.Z = bite.Min.X-scan, bite.Min.Z-scan, bite.Max.X+scan, bite.Max.Z+scan
	return bite
}

// Bitten reports whether a box from lo to hi touches the bite; one that only meets its side does not.
func Bitten(bite behavior.Box, lo, hi behavior.Vec3) bool {
	return hi.X > bite.Min.X && lo.X < bite.Max.X && hi.Y > bite.Min.Y && lo.Y < bite.Max.Y && hi.Z > bite.Min.Z && lo.Z < bite.Max.Z
}

// Spares reports whether an evoker counts a mob of these families as its own.
func Spares(families []string) bool { return slices.Contains(families, familyIllager) }
