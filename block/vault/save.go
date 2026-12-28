package vault

import (
	"maps"

	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// The saved keys of a vault. shared_data and server_data are only read, from vaults an
// older Helix saved.
const (
	keyConfig        = "config"
	keyKeyItem       = "key_item"
	keyLootTable     = "loot_table"
	keyActivation    = "activation_range"
	keyDeactivation  = "deactivation_range"
	keyDisplayLoot   = "override_loot_table_to_display"
	keyData          = "data"
	keyShared        = "shared_data"
	keyDisplayItem   = "display_item"
	keyConnected     = "connected_players"
	keyParticleRange = "connected_particle_range"
	keyServer        = "server_data"
	keyResumesAt     = "state_updating_resumes_at"
	keyToEject       = "items_to_eject"
	keyRewarded      = "rewarded_players"
	keyTotalEject    = "total_ejections_needed"
)

// ParticleRange is the connected particle range clients get.
const ParticleRange float32 = 4.5

// Load reads a saved vault, its items with read; a trial chamber template's vault gives only its config.
// The data of vaults an older Helix saved, under shared_data and server_data, loads too.
func Load(saved map[string]any, read func(map[string]any) item.Stack) Vault {
	v := New()
	v.saved = maps.Clone(saved)
	delete(v.saved, keyShared)
	delete(v.saved, keyServer)
	if c, ok := saved[keyConfig].(map[string]any); ok {
		if m, ok := c[keyKeyItem].(map[string]any); ok {
			v.key = item.FromNBT(m)
		}
		if lt, ok := c[keyLootTable].(string); ok {
			v.lootTable = loot.Path(lt)
		}
		if f, ok := c[keyActivation].(float32); ok {
			v.activation = f
		}
		if f, ok := c[keyDeactivation].(float32); ok {
			v.deactivation = f
		}
		if lt, ok := c[keyDisplayLoot].(string); ok {
			v.displayLoot = loot.Path(lt)
		}
	}
	if sd, ok := saved[keyShared].(map[string]any); ok {
		v.loadData(sd, read)
	}
	if sv, ok := saved[keyServer].(map[string]any); ok {
		v.loadData(sv, read)
	}
	if d, ok := saved[keyData].(map[string]any); ok {
		v.loadData(d, read)
	}
	return v
}

// loadData reads the vault's data fields found in d, its items with read.
func (v *Vault) loadData(d map[string]any, read func(map[string]any) item.Stack) {
	if m, ok := d[keyDisplayItem].(map[string]any); ok {
		v.display = read(m)
	}
	if t, ok := d[keyResumesAt].(int64); ok {
		v.resumeAt = t
	}
	switch n := d[keyTotalEject].(type) {
	case int64:
		v.totalEject = n
	case int32:
		v.totalEject = int64(n)
	}
	if _, ok := d[keyRewarded]; ok {
		v.rewarded = readIDs(d[keyRewarded])
	}
	if l, ok := d[keyToEject].([]any); ok {
		v.toEject = v.toEject[:0]
		for _, e := range l {
			if m, ok := e.(map[string]any); ok {
				if it := read(m); !it.Empty() {
					v.toEject = append(v.toEject, it)
				}
			}
		}
	}
}

// readIDs reads a list of unique IDs.
func readIDs(v any) []int64 {
	l, _ := v.([]any)
	var out []int64
	for _, e := range l {
		if id, ok := e.(int64); ok {
			out = append(out, id)
		}
	}
	return out
}

// idList is ids as a saved list.
func idList(ids []int64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

// configData is the vault's config as BDS saves it: the key only when set.
func (v *Vault) configData() map[string]any {
	c := map[string]any{
		keyLootTable:    v.lootTable,
		keyActivation:   v.activation,
		keyDeactivation: v.deactivation,
		keyDisplayLoot:  v.displayLoot,
	}
	if !v.key.Empty() {
		c[keyKeyItem] = v.key.NBT(0, false)
	}
	return c
}

// saveData is the vault's data as BDS saves it: the shown item only when there is one,
// the ejection count only above 0; the connected players are not saved.
func (v *Vault) saveData() map[string]any {
	eject := make([]any, len(v.toEject))
	for i, it := range v.toEject {
		eject[i] = it.NBT(0, false)
	}
	d := map[string]any{
		keyResumesAt: v.resumeAt,
		keyToEject:   eject,
		keyRewarded:  idList(v.rewarded),
	}
	if !v.display.Empty() {
		d[keyDisplayItem] = v.display.NBT(0, false)
	}
	if v.totalEject > 0 {
		d[keyTotalEject] = v.totalEject
	}
	return d
}

// Save is the vault at pos as BDS saves it: its config and data.
func (v *Vault) Save(pos cube.Pos) map[string]any {
	data := maps.Clone(v.saved)
	if data == nil {
		data = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	data[nbtkey.ID] = nbtkey.BlockEntityVault
	data[nbtkey.X], data[nbtkey.Y], data[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	data[keyConfig] = v.configData()
	data[keyData] = v.saveData()
	return data
}

// Network is what clients get of the vault at pos, as BDS sends it: the shown item (only when there is
// one), the connected players and the connected particle range.
func (v *Vault) Network(pos cube.Pos) map[string]any {
	data := map[string]any{
		nbtkey.ID: nbtkey.BlockEntityVault,
		nbtkey.X:  int32(pos[0]), nbtkey.Y: int32(pos[1]), nbtkey.Z: int32(pos[2]), //nolint:gosec // block coordinates fit int32
		nbtkey.IsMovable: uint8(1),
		keyConnected:     idList(v.connected),
		keyParticleRange: ParticleRange,
	}
	if !v.display.Empty() {
		data[keyDisplayItem] = v.display.ShownNBT()
	}
	return data
}
