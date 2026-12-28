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
	// children is how many slimes a split always makes; extraChildren the most it adds at
	// random.
	children      = 2
	extraChildren = 2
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

// Split is what a dead one of the size leaves: how many, and the component group of their size.
func Split(size int32, rnd behavior.Random) (n int32, group string) {
	return children + rnd.NextInt(extraChildren+1), sizeGroup(size / 2)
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
