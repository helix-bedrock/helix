// Package slime is what slimes and magma cubes do that their definitions do not carry, as BDS
// 1.26.70's slime code: when they are heard leaving the ground and landing, and how a dead one
// splits into smaller ones. The land particles and the squish shape are drawn by the client, as
// in BDS.
//
// API: internal (one mob's own numbers; actor/mob is the way to a slime).
package slime

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/protocol/packet"
)

const (
	// LandSize is the size a slime must be above to be heard landing; a magma cube's is 0.
	LandSize = 2
	// children is how many slimes a split always makes; extraChildren the most it adds at
	// random.
	children      = 2
	extraChildren = 2
	// splitSize is the smallest size that splits.
	splitSize = 2
	// bigSize is the smallest size with the big squish.
	bigSize = 2
)

// The component groups of the sizes, in the entity files of the slime and the magma cube.
const (
	groupSmall  = "minecraft:slime_small"
	groupMedium = "minecraft:slime_medium"
	groupLarge  = "minecraft:slime_large"
)

// The client events a slime or magma cube sends in its actor data as it lands or leaves the
// ground: the client squishes it and draws the land particles from them.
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

// Squish is the level sound event it plays at its feet when it leaves the ground, or lands, with
// the size it has; false for none. landSize is the size it must be above to be heard landing.
func Squish(size, landSize int32, landed bool) (sound string, ok bool) {
	if landed && size <= landSize || !landed && size <= 0 {
		return "", false
	}
	if size >= bigSize {
		return packet.SoundEventSquishBig, true
	}
	return packet.SoundEventSquishSmall, true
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
