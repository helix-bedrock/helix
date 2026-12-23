package raid

// The keys of a saved raid, as BDS writes them.
const (
	keyState      = "State"
	keyStatus     = "Status"
	keyGroup      = "GroupNum"
	keyGroups     = "NumGroups"
	keyGameTick   = "GameTick"
	keyTicks      = "Ticks"
	keySpawnX     = "SpawnX"
	keySpawnY     = "SpawnY"
	keySpawnZ     = "SpawnZ"
	keyRaiders    = "Raiders"
	keyNumRaiders = "NumRaiders"
	keyMaxHealth  = "TotalMaxHealth"
	keyFailures   = "SpawnFails"
	// keyRoot is the compound in the village's raid record that holds the raid.
	keyRoot = "Raid"
)

// Save is the raid as its village's raid record holds it.
func (r *Raid) Save() map[string]any {
	t := map[string]any{
		keyState: int32(r.state), keyStatus: int32(r.status),
		keyGroup: r.wave, keyGroups: r.waves,
		keyGameTick: r.gameTick, keyTicks: r.ticks,
		keySpawnX: r.place.X, keySpawnY: r.place.Y, keySpawnZ: r.place.Z,
		keyNumRaiders: r.spawned, keyMaxHealth: r.maxHealth, keyFailures: r.failures,
	}
	if len(r.raiders) > 0 { // BDS writes no empty list
		l := make([]any, len(r.raiders))
		for i, id := range r.raiders {
			l[i] = id
		}
		t[keyRaiders] = l
	}
	return map[string]any{keyRoot: t}
}

// Load reads a village's raid record; nil when it holds no raid that goes on. The countdowns
// of a fight start over and the heroes are not known any more, as in BDS.
func Load(record map[string]any) *Raid {
	t, ok := record[keyRoot].(map[string]any)
	if !ok {
		return nil
	}
	state, _ := t[keyState].(int32)
	status, _ := t[keyStatus].(int32)
	if State(state) < Prepare || State(state) >= Finished || Status(status) < Ongoing || Status(status) > Lost {
		return nil
	}
	r := &Raid{state: State(state), status: Status(status), cleared: clearedDelay, help: helpDelay}
	r.wave, _ = t[keyGroup].(uint8)
	r.waves, _ = t[keyGroups].(uint8)
	r.gameTick, _ = t[keyGameTick].(int64)
	r.ticks, _ = t[keyTicks].(int64)
	r.ticks = max(r.ticks, 0)
	r.place.X, _ = t[keySpawnX].(float32)
	r.place.Y, _ = t[keySpawnY].(float32)
	r.place.Z, _ = t[keySpawnZ].(float32)
	r.spawned, _ = t[keyNumRaiders].(uint8)
	r.maxHealth, _ = t[keyMaxHealth].(float32)
	r.failures, _ = t[keyFailures].(uint8)
	r.raiders = longs(t[keyRaiders])
	return r
}

// longs reads a list of longs, whichever slice the decoder made of it.
func longs(v any) []int64 {
	switch l := v.(type) {
	case []int64:
		return append([]int64(nil), l...)
	case []any:
		out := make([]int64, 0, len(l))
		for _, e := range l {
			if id, ok := e.(int64); ok {
				out = append(out, id)
			}
		}
		return out
	}
	return nil
}
