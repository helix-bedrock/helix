package mob

import "github.com/helix-bedrock/helix-data/entityname"

// Slimes and magma cubes, as BDS 1.26.60's slime code, which their definitions do not carry:
//
//   - leaving the ground plays squish.big (size 2 and up) or squish.small at the feet when
//     the size is above 0; landing plays the same when the size is above the type's
//     minimum (2 for slimes, so only big ones, 0 for magma cubes);
//   - a dead slime of size 2 or more, when removed, splits into 2 to 4 born slimes of its
//     type and half its size (the size's component group), named as it was.
//
// The land particles and the squish shape are drawn by the client, as in BDS.

const (
	nameSlime = "minecraft:slime"
	// soundSquishBig and soundSquishSmall are the LevelSoundEvent IDs.
	soundSquishBig   = 22
	soundSquishSmall = 23
	// slimeChildren is how many slimes a split always makes; slimeExtraChildren the most
	// it adds at random.
	slimeChildren      = 2
	slimeExtraChildren = 2
	// slimeSplitSize is the smallest size that splits.
	slimeSplitSize = 2
)

// slimeLandSize is the size a slime type must be above to play its land sound.
func slimeLandSize(typ string) (int32, bool) {
	switch typ {
	case nameSlime:
		return 2, true
	case entityname.MagmaCube:
		return 0, true
	}
	return 0, false
}

// slimeSizeGroups are the size component groups by size, as BDS sets them.
func slimeSizeGroup(size int32) string {
	switch {
	case size <= 1:
		return "minecraft:slime_small"
	case size == 2:
		return "minecraft:slime_medium"
	}
	return "minecraft:slime_large"
}

// slimeSounds plays the jump and land squish. Runs: move, after the body moved.
func (m *Mob) slimeSounds() {
	land, ok := slimeLandSize(m.typ)
	if !ok || m.body.OnGround == m.wasOnGround {
		return
	}
	size := m.Variant()
	if m.body.OnGround && size <= land || !m.body.OnGround && size <= 0 {
		return
	}
	sound := soundSquishSmall
	if size >= 2 {
		sound = soundSquishBig
	}
	m.PlaySoundAt(sound, m.body.Pos)
}

// queueSlimeSplit queues the split of a dead slime being removed. Runs: move.
func (m *Mob) queueSlimeSplit() {
	if _, ok := slimeLandSize(m.typ); ok && m.Dead() && m.Variant() >= slimeSplitSize {
		m.do(op{kind: opSlimeSplit})
	}
}

// slimeSplit spawns the dead slime's children. A child that cannot spawn is skipped, as in
// BDS. Runs: Apply.
func (m *Mob) slimeSplit() {
	h, ok := m.hooks.(SpawnHooks)
	if !ok {
		return
	}
	size := m.Variant() / 2
	n := slimeChildren + m.v.rnd.NextInt(slimeExtraChildren+1)
	for range n {
		c := h.SpawnEntity(m, m.typ, "", spawnBorn)
		if c == nil {
			continue
		}
		c.AddGroup(slimeSizeGroup(size))
		if m.nameTag != "" {
			c.SetNameTag(m.nameTag)
		}
	}
}
