package player

import (
	"maps"

	"github.com/helix-bedrock/entity/sensor"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/nbtnum"
)

// The keys BDS saves a mob's counting components under.
const (
	// mobKeyTimerDue is the world tick minecraft:timer fires at, and mobKeyTimerFired set once it did.
	mobKeyTimerDue   = "TimeStamp"
	mobKeyTimerFired = "HasExecuted"
	// mobKeySpawns are minecraft:spawn_entity's entries, each with its ticks left and whether it is
	// done.
	mobKeySpawns    = "entries"
	mobKeySpawnWait = "SpawnTimer"
	mobKeySpawnDone = "StopSpawning"
	// mobKeyTemper is minecraft:tamemount's temper.
	mobKeyTemper = "Temper"
	// mobKeyDoubles is the tick from which an allay doubles again.
	mobKeyDoubles = "AllayDuplicationCooldown"
	// mobKeyBribe is the ticks left of minecraft:bribeable's bribe.
	mobKeyBribe = "BribeTime"
	// mobKeyCrops is how many crops minecraft:grows_crop still grows.
	mobKeyCrops = "grows_crop.charges"
	// mobKeyDrying is the ticks until minecraft:drying_out_timer has dried the mob out, and
	// mobKeyDryState its state.
	mobKeyDrying   = "TicksRemainingUntilDryOut"
	mobKeyDryState = "State"
	// fuseKey is the ticks left of minecraft:explode's fuse, and fuseLitKey set while it burns.
	fuseKey    = "Fuse"
	fuseLitKey = "IsFuseLit"
)

// saveClocks writes what a mob's counting components have left, and takes out what an earlier save
// had for those it no longer has.
func saveClocks(data map[string]any, c mob.SavedClocks) {
	for _, key := range [...]string{
		mobKeyTimerDue, mobKeyTimerFired, mobKeySpawns, mobKeyTemper, mobKeyBribe, mobKeyCrops, mobKeyDoubles,
		mobKeyDrying, mobKeyDryState, fuseKey, fuseLitKey,
	} {
		delete(data, key)
	}
	if t := c.Timer; t != nil {
		data[mobKeyTimerDue] = int64(t.Due) //nolint:gosec // a tick of the world
		data[mobKeyTimerFired] = nbtnum.Bool(t.Fired)
	}
	if c.Doubles > 0 {
		data[mobKeyDoubles] = int64(c.Doubles) //nolint:gosec // a tick of the world
	}
	if len(c.Spawns) > 0 {
		list := make([]any, 0, len(c.Spawns))
		for _, s := range c.Spawns {
			list = append(list, map[string]any{mobKeySpawnWait: s.Wait, mobKeySpawnDone: nbtnum.Bool(s.Done)})
		}
		data[mobKeySpawns] = list
	}
	for key, v := range map[string]*int32{mobKeyTemper: c.Temper, mobKeyBribe: c.Bribe, mobKeyCrops: c.Crops} {
		if v != nil {
			data[key] = *v
		}
	}
	if d := c.Drying; d != nil {
		data[mobKeyDrying], data[mobKeyDryState] = d.Left, d.State
	}
	if f := c.Fuse; f != nil {
		data[fuseKey] = uint8(f.Left) //nolint:gosec // BDS saves it as a byte
		data[fuseLitKey] = nbtnum.Bool(f.Lit)
	}
}

// loadClocks reads what a mob's counting components had left.
func loadClocks(data map[string]any) mob.SavedClocks {
	var c mob.SavedClocks
	if due, ok := data[mobKeyTimerDue].(int64); ok {
		c.Timer = &sensor.TimerProgress{Due: uint64(max(due, 0)), Fired: savedTrue(data[mobKeyTimerFired])} //nolint:gosec // clamped
	}
	if at, ok := data[mobKeyDoubles].(int64); ok {
		c.Doubles = uint64(max(at, 0)) //nolint:gosec // clamped
	}
	for _, m := range compoundList(data[mobKeySpawns]) {
		wait, _ := m[mobKeySpawnWait].(int32)
		c.Spawns = append(c.Spawns, state.SpawnProgress{Wait: wait, Done: savedTrue(m[mobKeySpawnDone])})
	}
	c.Temper, c.Bribe, c.Crops = savedInt(data, mobKeyTemper), savedInt(data, mobKeyBribe), savedInt(data, mobKeyCrops)
	if left := savedInt(data, mobKeyDrying); left != nil {
		c.Drying = &mob.SavedDrying{Left: *left}
		c.Drying.State, _ = data[mobKeyDryState].(int32)
	}
	if left, ok := data[fuseKey].(uint8); ok {
		c.Fuse = &mob.SavedFuse{Left: int32(left), Lit: savedTrue(data[fuseLitKey])}
	}
	return c
}

// savedInt is a saved int, nil without one.
func savedInt(data map[string]any, key string) *int32 {
	v, ok := data[key].(int32)
	if !ok {
		return nil
	}
	return &v
}

// A limited life (a summoned entity's entity_lifespan) is saved as BDS 1.26.60 does: the ticks
// left, only while there are any, under the actor's internal components.

const (
	keyInternalComponents = "internalComponents"
	keyLimitedLifetime    = "ActorLimitedLifetimeComponent"
	keyLimitedLife        = "limitedLife"
)

// saveLimitedLife writes the ticks left into data, or takes a saved life away at 0.
func saveLimitedLife(data map[string]any, ticks int32) {
	old, _ := data[keyInternalComponents].(map[string]any)
	if _, had := old[keyLimitedLifetime]; !had && ticks <= 0 {
		return
	}
	// A copy: the saved data may still be read elsewhere.
	c := maps.Clone(old)
	if c == nil {
		c = map[string]any{}
	}
	delete(c, keyLimitedLifetime)
	if ticks > 0 {
		c[keyLimitedLifetime] = map[string]any{keyLimitedLife: ticks}
	}
	data[keyInternalComponents] = c
}

// loadLimitedLife is the ticks left in data, 0 for no limit.
func loadLimitedLife(data map[string]any) int32 {
	c, _ := data[keyInternalComponents].(map[string]any)
	l, _ := c[keyLimitedLifetime].(map[string]any)
	ticks, _ := l[keyLimitedLife].(int32)
	return max(ticks, 0)
}
