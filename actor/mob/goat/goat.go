// Package goat is a goat's horns, as BDS 1.26.70 has them. A goat starts with two. Each time its
// definition is read again a baby has none, and an adult whose ID rolls it (one goat in ten) has
// one; growing up gives two. Ramming a horn block without hitting anyone breaks one off.
//
// API: internal (one mob's own numbers; actor/mob is the way to a goat).
package goat

import (
	wgrand "github.com/helix-bedrock/worldgen/rand"

	"github.com/helix-bedrock/helix-data/blockname"
)

const (
	// Horns is a goat's full set.
	Horns = 2
	// Screamer is a screaming goat's variant.
	Screamer = 1

	// oneHornChance is one in how many have a single horn.
	oneHornChance = 10
	// hornKinds is how many horns a goat can drop, and as many again for a screaming goat.
	hornKinds = 4
	// idHashMix is the mix in BDS's hash of an actor ID.
	idHashMix = 0x9E3779B9
)

// hornBlocks are the blocks that break a horn off.
var hornBlocks = map[string]bool{
	blockname.Stone: true, blockname.PackedIce: true, blockname.CoalOre: true,
	blockname.CopperOre: true, blockname.IronOre: true, blockname.EmeraldOre: true,
	blockname.OakLog: true, blockname.SpruceLog: true, blockname.BirchLog: true,
	blockname.JungleLog: true, blockname.AcaciaLog: true, blockname.DarkOakLog: true,
	blockname.MangroveLog: true, blockname.CherryLog: true, blockname.PaleOakLog: true,
	blockname.PoplarLog: true,
}

// BreaksHorn reports whether ramming the block breaks a horn off.
func BreaksHorn(block string) bool { return hornBlocks[block] }

// Roll is the number of horns the goat with the ID has once its definition is read; false when it
// keeps what it has.
func Roll(id int64, baby bool) (horns int32, ok bool) {
	switch {
	case baby:
		return 0, true
	case idRandom(id, oneHornChance) == 0:
		return 1, true
	}
	return 0, false
}

// HornKind is the aux value of the horn item the goat with the ID drops.
func HornKind(id int64, screamer bool) int32 {
	kind := idRandom(id, hornKinds)
	if screamer {
		kind += hornKinds
	}
	return kind
}

// idRandom is a random number below n that is always the same for the goat with the ID.
func idRandom(id int64, n int32) int32 { return wgrand.NewMT(idHash(id)).IntN(n) }

// idHash is BDS's hash of an actor ID, its upper half first.
func idHash(id int64) uint32 {
	hi := uint32(id>>32) + idHashMix                     //nolint:gosec // the bits, as BDS
	carry := uint32(uint64(id>>32+idHashMix) >> 2)       //nolint:gosec // the bits, as BDS
	return hi ^ (hi<<6 + uint32(id) + idHashMix + carry) //nolint:gosec // the bits, as BDS
}
