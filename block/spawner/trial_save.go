package spawner

import (
	"maps"

	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// The saved keys of a trial spawner (save order).
const (
	keyRequiredRange = "required_player_range"
	keyRegistered    = "registered_players"
	keyCurrentMobs   = "current_mobs"
	keyTotalSpawned  = "total_mobs_spawned"
	keyNextSpawn     = "next_mob_spawns_at"
	keyCooldownEnd   = "cooldown_end_at"
	keySelectedLoot  = "selected_loot_table"
	KeySpawnData     = "spawn_data"
	KeyNormalConfig  = "normal_config"
	KeyOminousConfig = "ominous_config"
	// keyUUID is the actor ID in each entry of the player and mob lists.
	keyUUID = "uuid"
)

// NewTrial is a trial spawner with BDS's defaults and no mobs.
func (c *Configs) NewTrial() Trial {
	return Trial{requiredRange: RequiredRange, normal: c.Without, ominous: c.Without}
}

// LoadTrial reads a saved trial spawner as BDS does.
func (c *Configs) LoadTrial(saved map[string]any) Trial {
	t := c.NewTrial()
	t.saved = maps.Clone(saved)
	if v, ok := nbtnum.IntAt(saved, keyRequiredRange); ok {
		t.requiredRange = v
	}
	t.registered = readIDs(saved[keyRegistered])
	t.tracked = readIDs(saved[keyCurrentMobs])
	t.totalSpawned, _ = nbtnum.IntAt(saved, keyTotalSpawned)
	t.nextSpawn, _ = saved[keyNextSpawn].(int64)
	t.cooldownEnd, _ = saved[keyCooldownEnd].(int64)
	if v, ok := saved[keySelectedLoot].(string); ok {
		t.selectedLoot = v
	}
	t.normal = c.Read(saved[KeyNormalConfig])
	t.ominous = c.Read(saved[KeyOminousConfig])
	if d, ok := saved[KeySpawnData].(map[string]any); ok {
		t.next = ReadNext(d)
	}
	return t
}

// readIDs reads a list of {uuid} compounds.
func readIDs(v any) []int64 {
	l, _ := v.([]any)
	var out []int64
	for _, e := range l {
		if m, ok := e.(map[string]any); ok {
			if id, ok := m[keyUUID].(int64); ok {
				out = append(out, id)
			}
		}
	}
	return out
}

// idList is ids as a list of {uuid} compounds.
func idList(ids []int64) []any {
	out := make([]any, 0, len(ids))
	for _, id := range ids {
		out = append(out, map[string]any{keyUUID: id})
	}
	return out
}

// Save is the spawner at pos as BDS saves it.
func (t *Trial) Save(pos cube.Pos) map[string]any {
	data := maps.Clone(t.saved)
	if data == nil {
		data = map[string]any{}
	}
	data[nbtkey.ID] = nbtkey.BlockEntityTrialSpawner
	data[nbtkey.X], data[nbtkey.Y], data[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	data[keyRequiredRange] = t.requiredRange
	data[keyRegistered] = idList(t.registered)
	data[keyCurrentMobs] = idList(t.tracked)
	data[keyTotalSpawned] = t.totalSpawned
	data[keyNextSpawn] = t.nextSpawn
	data[keyCooldownEnd] = t.cooldownEnd
	delete(data, keySelectedLoot)
	if t.selectedLoot != "" {
		data[keySelectedLoot] = t.selectedLoot
	}
	delete(data, KeySpawnData)
	if t.next != nil {
		data[KeySpawnData] = t.next.Next()
	}
	data[KeyNormalConfig] = t.normal.Save()
	data[KeyOminousConfig] = t.ominous.Save()
	return data
}

// Network is what clients get of the spawner at pos: where it is and, as BDS 1.26.70 sends it (packet
// capture), only the current mob as it is saved, {spawn_data: {TypeId, Weight}}, from which the client
// draws the spinning mob; none while there is none.
func (t *Trial) Network(pos cube.Pos) map[string]any {
	m := map[string]any{
		nbtkey.ID: nbtkey.BlockEntityTrialSpawner, nbtkey.IsMovable: uint8(1),
		nbtkey.X: int32(pos[0]), nbtkey.Y: int32(pos[1]), nbtkey.Z: int32(pos[2]), //nolint:gosec // block coordinates fit int32
	}
	if t.next != nil {
		m[KeySpawnData] = t.next.Next()
	}
	return m
}
