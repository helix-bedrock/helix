package commandblock

import (
	"maps"
	"unicode/utf8"

	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// BDS's NBT keys of a command block entity; those of baseKeys are a command
// block minecart's too. The conditional mode key is spelt without the "t" in BDS's load and save both,
// and kept so.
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
	// keyFilteredName is the custom name without bad language, saved only with a name.
	keyFilteredName = "FilteredCustomName"
	// keyRawOutput is whether the last output is a raw text message: never one of Helix's.
	keyRawOutput         = "LastOutputIsRawMessage"
	keyPowered           = "powered"
	keyAuto              = "auto"
	keyConditionMet      = "conditionMet"
	keyLPCommandMode     = "LPCommandMode"
	keyLPConditionalMode = "LPCondionalMode"
	keyLPRedstoneMode    = "LPRedstoneMode"
	// keyCommandJSON is the key of very old command blocks; only its presence is read.
	keyCommandJSON = "CommandJSON"
)

// EntityID is the id of the command block entity.
const EntityID = "CommandBlock"

// baseKeys are the keys a command block and a command block minecart both read and write themselves.
var baseKeys = [...]string{
	keyCommand, keyCustomName, keyLastOutput, keyLastOutputParams, keyTrackOutput,
	keySuccessCount, keyTickDelay, keyExecuteOnFirstTick, keyVersion, keyLastExecution,
	keyFilteredName, keyRawOutput,
}

// blockKeys are the keys only the block has.
var blockKeys = [...]string{
	keyPowered, keyAuto, keyConditionMet, keyLPCommandMode, keyLPConditionalMode,
	keyLPRedstoneMode,
}

// Command block versions, as BDS stores them in Version.
const (
	// version is the version BDS sets whenever the command text changes, and the
	// one of a saved block without the key.
	version int32 = 57
	// versionJSON is the version of a saved block from the CommandJSON days.
	versionJSON int32 = 2
)

// maxLastOutput is how many bytes of LastOutput BDS saves.
const maxLastOutput = 32767

// Load brings back a saved command block as BDS reads one (see Base.load).
func (t *Table) Load(saved map[string]any) *Block {
	cb := t.New()
	cb.loaded = false
	cb.load(saved)
	cb.powered = flag(saved, keyPowered)
	cb.auto = flag(saved, keyAuto)
	cb.conditionMet = flag(saved, keyConditionMet)
	cb.lpMode, _ = saved[keyLPCommandMode].(int32)
	cb.lpConditional = flag(saved, keyLPConditionalMode)
	cb.lpRedstone = flag(saved, keyLPRedstoneMode)
	for _, k := range blockKeys {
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
	cb.save(m)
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
