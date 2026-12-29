// Package slime is what slimes and magma cubes do that their definitions do not carry, as BDS
// 1.26.70's slime code: what tells the client that one jumped or landed, and how a dead one splits
// into smaller ones. The client draws the land particles and the squish, and plays its sound.
//
// API: internal (one mob's own numbers; actor/mob is the way to a slime).
package slime

import (
	"github.com/helix-bedrock/entity/behavior"
)

const (
	// splitSize is the smallest size that splits.
	splitSize = 2
)

// The component groups of the sizes, in the entity files of the slime and the magma cube.
const (
	groupSmall  = "minecraft:slime_small"
	groupMedium = "minecraft:slime_medium"
	groupLarge  = "minecraft:slime_large"
)

// The client events a slime or magma cube sends in its actor data as it lands or leaves the
// ground: the client squishes it, draws the land particles and plays the sound from them.
const (
	clientEventLanded byte = 1
	clientEventJumped byte = 2
)

// ClientEvent is the client event of a landing, or of a jump when landed is false.
func ClientEvent(landed bool) byte {
	if landed {
		return clientEventLanded
	}
	return clientEventJumped
}

// Splits reports whether a dead one of the size leaves smaller ones when it is removed.
func Splits(size int32) bool { return size >= splitSize }

// Litter is what a dead one of a type leaves when it splits. The zero value leaves nothing.
type Litter struct {
	// Least is how many it always leaves; Extra the most it adds at random.
	Least, Extra int32
	// Halved gives the children half the size of the dead one. Without it their definition
	// decides, as they are born.
	Halved bool
}

// The litters, by type.
var (
	// SlimeLitter is that of slimes and magma cubes.
	SlimeLitter = Litter{Least: 2, Extra: 2, Halved: true}
	// SulfurLitter is that of the sulfur cube.
	SulfurLitter = Litter{Least: 2}
)

// Split is what a dead one of the size leaves: how many, and the component group of their size,
// empty when their definition decides it.
func (l Litter) Split(size int32, rnd behavior.Random) (n int32, group string) {
	n = l.Least
	if l.Extra > 0 {
		n += rnd.NextInt(l.Extra + 1)
	}
	if l.Halved {
		group = sizeGroup(size / 2)
	}
	return n, group
}

// sizeGroup is the component group of a size, as BDS sets them.
func sizeGroup(size int32) string {
	switch {
	case size <= 1:
		return groupSmall
	case size == 2:
		return groupMedium
	}
	return groupLarge
}
