package commandblock

import (
	"maps"
	"unicode/utf8"

	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// BDS's NBT keys of a command block entity. The conditional mode key is spelt without the
// "t" in BDS's load and save both, and kept so.
const (
	keyCommand            = "Command"
	keyCustomName         = "CustomName"
	keyLastOutput         = "LastOutput"
	keyLastOutputParams   = "LastOutputParams"
	keyTrackOutput        = "TrackOutput"
	keySuccessCount       = "SuccessCount"
	keyTickDelay          = "TickDelay"
	keyExecuteOnFirstTick = "ExecuteOnFirstTick"
	keyVersion            = "Version"
	keyLastExecution      = "LastExecution"
	keyPowered            = "powered"
	keyAuto               = "auto"
	keyConditionMet       = "conditionMet"
	keyLPCommandMode      = "LPCommandMode"
	keyLPConditionalMode  = "LPCondionalMode"
	keyLPRedstoneMode     = "LPRedstoneMode"
	// keyCommandJSON is the key of very old command blocks; only its presence is read.
	keyCommandJSON = "CommandJSON"
)

// EntityID is the id of the command block entity.
const EntityID = "CommandBlock"

// ownKeys are the keys the block entity reads and writes itself.
var ownKeys = [...]string{
	keyCommand, keyCustomName, keyLastOutput, keyLastOutputParams, keyTrackOutput,
	keySuccessCount, keyTickDelay, keyExecuteOnFirstTick, keyVersion, keyLastExecution,
	keyPowered, keyAuto, keyConditionMet, keyLPCommandMode, keyLPConditionalMode,
	keyLPRedstoneMode,
}

// Command block versions, as BDS stores them in Version.
const (
	// version is the version BDS sets whenever the command text changes, and the
	// one of a saved block without the key.
	version int32 = 39
	// versionJSON is the version of a saved block from the CommandJSON days.
	versionJSON int32 = 2
)

// maxLastOutput is how many bytes of LastOutput BDS saves.
const maxLastOutput = 32767

// Load brings back a saved command block as BDS reads one: missing keys keep the
// defaults, LastOutput is read only while TrackOutput is on, and a block without Version
// gets 2 if it is from the CommandJSON days, else 39.
func (t *Table) Load(saved map[string]any) *Block {
	cb := t.New()
	cb.loaded = false
	cb.saved = maps.Clone(saved)
	cb.Command, _ = saved[keyCommand].(string)
	cb.CustomName, _ = saved[keyCustomName].(string)
	if v, ok := saved[keyTrackOutput].(uint8); ok {
		cb.TrackOutput = v != 0
	}
	if cb.TrackOutput {
		cb.LastOutput, _ = saved[keyLastOutput].(string)
	}
	if list, ok := saved[keyLastOutputParams].([]any); ok {
		cb.LastOutputParams = make([]string, 0, len(list))
		for _, v := range list {
			if p, ok := v.(string); ok {
				cb.LastOutputParams = append(cb.LastOutputParams, p)
			}
		}
	}
	cb.SuccessCount, _ = saved[keySuccessCount].(int32)
	cb.TickDelay, _ = saved[keyTickDelay].(int32)
	cb.ExecuteOnFirstTick = flag(saved, keyExecuteOnFirstTick)
	if v, ok := saved[keyVersion].(int32); ok {
		cb.Version = v
	} else if _, old := saved[keyCommandJSON]; old {
		cb.Version = versionJSON
	}
	cb.LastExecution, _ = saved[keyLastExecution].(int64)
	cb.powered = flag(saved, keyPowered)
	cb.auto = flag(saved, keyAuto)
	cb.conditionMet = flag(saved, keyConditionMet)
	cb.lpMode, _ = saved[keyLPCommandMode].(int32)
	cb.lpConditional = flag(saved, keyLPConditionalMode)
	cb.lpRedstone = flag(saved, keyLPRedstoneMode)
	for _, k := range ownKeys {
		delete(cb.saved, k)
	}
	return cb
}

// flag reads a saved byte flag, false when missing.
func flag(saved map[string]any, key string) bool {
	v, _ := saved[key].(uint8)
	return v != 0
}

// SaveData is the block as BDS saves it; clients get the same.
func (cb *Block) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(cb.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = EntityID
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	m[keyCommand] = cb.Command
	m[keyCustomName] = cb.CustomName
	m[keyLastOutput] = truncateOutput(cb.LastOutput)
	params := make([]any, len(cb.LastOutputParams))
	for i, p := range cb.LastOutputParams {
		params[i] = p
	}
	m[keyLastOutputParams] = params
	m[keyTrackOutput] = nbtnum.Bool(cb.TrackOutput)
	m[keySuccessCount] = cb.SuccessCount
	m[keyTickDelay] = cb.TickDelay
	m[keyExecuteOnFirstTick] = nbtnum.Bool(cb.ExecuteOnFirstTick)
	m[keyVersion] = cb.Version
	m[keyLastExecution] = cb.LastExecution
	m[keyPowered] = nbtnum.Bool(cb.powered)
	m[keyAuto] = nbtnum.Bool(cb.auto)
	m[keyConditionMet] = nbtnum.Bool(cb.conditionMet)
	m[keyLPCommandMode] = cb.lpMode
	m[keyLPConditionalMode] = nbtnum.Bool(cb.lpConditional)
	m[keyLPRedstoneMode] = nbtnum.Bool(cb.lpRedstone)
	return m
}

// truncateOutput cuts the last output to the bytes BDS saves, at a character boundary.
func truncateOutput(s string) string {
	if len(s) <= maxLastOutput {
		return s
	}
	n := maxLastOutput
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// NetworkData is the save: BDS sends clients the same compound.
func (cb *Block) NetworkData(pos cube.Pos) map[string]any { return cb.SaveData(pos) }
