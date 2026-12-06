package mob

import (
	"slices"

	"github.com/helix-bedrock/entity/behavior"
)

// What random_search_and_dig needs of a mob (behavior.GroundDigger): the sniffer walks to
// a patch of dirt, digs, and brings up an item of a loot table.

// defaultDigBlocks is the ground a dig goal without target_blocks digs in. BDS's own list
// is two dirt block tags and five more blocks, which were not read; this is the dirt
// family. The sniffer names its own blocks, so nothing vanilla uses it.
var defaultDigBlocks = []string{
	"minecraft:dirt", "minecraft:coarse_dirt", "minecraft:grass_block", "minecraft:podzol",
	"minecraft:dirt_with_roots", "minecraft:moss_block", "minecraft:mud", "minecraft:muddy_mangrove_roots",
}

// ActorRotation implements behavior.GroundDigger: the mob's pitch and yaw.
func (m *Mob) ActorRotation() (pitch, yaw float32) { return m.pitch, m.yaw }

// SpawnLoot implements behavior.GroundDigger: the table is rolled and its items spawn at p
// at Apply. It reports that something will come up whenever a table is named, since the
// roll is not known while the mob thinks.
func (m *Mob) SpawnLoot(table string, p behavior.Vec3) bool {
	if table == "" {
		return false
	}
	m.do(op{kind: opDropLoot, name: table, at: p, id: behavior.NoID, n: -1})
	return true
}

// DefaultDigBlock implements behavior.GroundDigger.
func (m *Mob) DefaultDigBlock(b behavior.Block) bool {
	return slices.Contains(defaultDigBlocks, b.Name)
}
