package mob

import (
	"github.com/helix-bedrock/protocol"
	wgrand "github.com/helix-bedrock/worldgen/rand"
)

// Goat horns, as BDS 1.26.60. A goat starts with two. Each time its definition is read again
// a baby has none, and an adult whose ID rolls it (one goat in ten) has one; growing up
// gives two. Ramming a horn block without hitting anyone breaks one off (ram.go,
// player/goatram.go).

const (
	typeGoat = "minecraft:goat"
	// dataHorns is the horn count's actor data.
	dataHorns = protocol.EntityDataKeyGoatHornCount
	// goatHorns is a goat's full set; oneHornChance is one in how many have a single one.
	goatHorns     = 2
	oneHornChance = 10
	// hornKinds is how many horns a goat can drop, and as many again for a screaming goat.
	hornKinds = 4
	// goatScreamer is a screaming goat's variant.
	goatScreamer = 1
	// idHashMix is the mix in BDS's hash of an actor ID.
	idHashMix = 0x9E3779B9
)

// hornBlocks are the blocks that break a horn off.
var hornBlocks = map[string]bool{
	"minecraft:stone": true, "minecraft:packed_ice": true, "minecraft:coal_ore": true,
	"minecraft:copper_ore": true, "minecraft:iron_ore": true, "minecraft:emerald_ore": true,
	"minecraft:oak_log": true, "minecraft:spruce_log": true, "minecraft:birch_log": true,
	"minecraft:jungle_log": true, "minecraft:acacia_log": true, "minecraft:dark_oak_log": true,
	"minecraft:mangrove_log": true, "minecraft:cherry_log": true, "minecraft:pale_oak_log": true,
	"minecraft:poplar_log": true,
}

// startHorns gives a goat being made its horns.
func (m *Mob) startHorns() {
	if m.typ == typeGoat {
		m.setData(dataHorns, int32(goatHorns))
	}
}

// rollHorns is the goat's part of reading its definition.
func (m *Mob) rollHorns() {
	if m.typ != typeGoat {
		return
	}
	switch {
	case m.Baby():
		stateMob{m}.SetIntData(dataHorns, 0)
	case m.idRandom(oneHornChance) == 0:
		stateMob{m}.SetIntData(dataHorns, 1)
	}
}

// GrewUp implements state.Grower.
func (s stateMob) GrewUp() { s.startHorns() }

// screamer reports a screaming goat.
func (m *Mob) screamer() bool {
	v, _ := m.lookupInt(protocol.EntityDataKeyVariant)
	return m.typ == typeGoat && v == goatScreamer
}

// BreakHorn takes one of the goat's horns and returns the horn item's aux value, which its
// ID and whether it screams pick; false when it has none. Runs: Apply.
func (m *Mob) BreakHorn() (aux int32, ok bool) {
	n, _ := m.lookupInt(dataHorns)
	if m.typ != typeGoat || n <= 0 {
		return 0, false
	}
	m.setData(dataHorns, n-1)
	aux = m.idRandom(hornKinds)
	if m.screamer() {
		aux += hornKinds
	}
	return aux, true
}

// idRandom is a random number below n that is always the same for this mob.
func (m *Mob) idRandom(n int32) int32 {
	return wgrand.NewMT(idHash(int64(m.id))).IntN(n)
}

// idHash is BDS's hash of an actor ID, its upper half first.
func idHash(id int64) uint32 {
	hi := uint32(id>>32) + idHashMix                     //nolint:gosec // the bits, as BDS
	carry := uint32(uint64(id>>32+idHashMix) >> 2)       //nolint:gosec // the bits, as BDS
	return hi ^ (hi<<6 + uint32(id) + idHashMix + carry) //nolint:gosec // the bits, as BDS
}
