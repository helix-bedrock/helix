package command

import (
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/effectname"
	"github.com/helix-bedrock/helix/game/daytime"
)

// The names of the enums BDS sends, for SetEnumOptions and plugin enums that share them.
const (
	EnumItem       = commandenum.Item
	EnumBlock      = commandenum.Block
	EnumBoolean    = commandenum.Boolean
	EnumGameMode   = commandenum.GameMode
	EnumDifficulty = commandenum.Difficulty
	EnumDimension  = commandenum.Dimension
	EnumEntityType = commandenum.EntityType
	EnumBiome      = commandenum.Biome
	// EnumUnlockableRecipe is the recipes /recipe unlocks, and * for all.
	EnumUnlockableRecipe  = commandenum.UnlockableRecipeValues
	EnumEnchant           = commandenum.Enchant
	EnumEffect            = commandenum.Effect
	EnumDamageCause       = commandenum.DamageCause
	EnumEquipmentSlot     = commandenum.EntityEquipmentSlot
	EnumBoolGameRule      = commandenum.BoolGameRule
	EnumIntGameRule       = commandenum.IntGameRule
	EnumEasing            = commandenum.Easing
	EnumStructureRotation = commandenum.Rotation
	EnumMirror            = commandenum.Mirror
	EnumWeather           = commandenum.WeatherType
	EnumHudElement        = commandenum.HudElement
	EnumHudVisibility     = commandenum.HudVisibility
	EnumPermissionLevel   = commandenum.PermissionLevel
	EnumTimeSpec          = "TimeSpec"
	EnumFillMode          = commandenum.FillMode
	EnumSetBlockMode      = commandenum.SetBlockMode
)

// GameMode is a game mode, from BDS's GameMode list.
type GameMode string

// Type is BDS's name of the list.
func (GameMode) Type() string { return EnumGameMode }

// Difficulty is a difficulty, from BDS's Difficulty list.
type Difficulty string

// Type is BDS's name of the list.
func (Difficulty) Type() string { return EnumDifficulty }

// Dimension is a dimension, from BDS's Dimension list.
type Dimension string

// Type is BDS's name of the list.
func (Dimension) Type() string { return EnumDimension }

// EntityType is an entity type, filled from the registry, from BDS's EntityType list.
type EntityType string

// Type is BDS's name of the list.
func (EntityType) Type() string { return EnumEntityType }

// Biome is a biome, filled from the registry, from BDS's Biome list.
type Biome string

// Type is BDS's name of the list.
func (Biome) Type() string { return EnumBiome }

// Enchant is an enchantment, from BDS's Enchant list.
type Enchant string

// Type is BDS's name of the list.
func (Enchant) Type() string { return EnumEnchant }

// Effect is an effect, from BDS's Effect list.
type Effect string

// Type is BDS's name of the list.
func (Effect) Type() string { return EnumEffect }

// DamageCause is a damage cause, from BDS's DamageCause list.
type DamageCause string

// Type is BDS's name of the list.
func (DamageCause) Type() string { return EnumDamageCause }

// EquipmentSlot is an equipment slot, from BDS's EntityEquipmentSlot list.
type EquipmentSlot string

// Type is BDS's name of the list.
func (EquipmentSlot) Type() string { return EnumEquipmentSlot }

// BoolGameRule is a true or false game rule, from BDS's BoolGameRule list.
type BoolGameRule string

// Type is BDS's name of the list.
func (BoolGameRule) Type() string { return EnumBoolGameRule }

// AsTyped keeps the case the rule was typed in, which BDS answers with.
func (BoolGameRule) AsTyped() {}

// IntGameRule is a number game rule, from BDS's IntGameRule list.
type IntGameRule string

// Type is BDS's name of the list.
func (IntGameRule) Type() string { return EnumIntGameRule }

// AsTyped keeps the case the rule was typed in, which BDS answers with.
func (IntGameRule) AsTyped() {}

// Easing is a camera easing, from BDS's Easing list.
type Easing string

// Type is BDS's name of the list.
func (Easing) Type() string { return EnumEasing }

// StructureRotation is a structure rotation, from BDS's Rotation list.
type StructureRotation string

// Type is BDS's name of the list.
func (StructureRotation) Type() string { return EnumStructureRotation }

// Mirror is a structure mirror, from BDS's Mirror list.
type Mirror string

// Type is BDS's name of the list.
func (Mirror) Type() string { return EnumMirror }

// Weather is a weather, from BDS's WeatherType list.
type Weather string

// Type is BDS's name of the list.
func (Weather) Type() string { return EnumWeather }

// HudElement is a HUD element, from BDS's HudElement list.
type HudElement string

// Type is BDS's name of the list.
func (HudElement) Type() string { return EnumHudElement }

// HudVisibility is hide or reset, from BDS's HudVisibility list.
type HudVisibility string

// Type is BDS's name of the list.
func (HudVisibility) Type() string { return EnumHudVisibility }

// PermissionLevel is a permission level, from BDS's PermissionLevel list.
type PermissionLevel string

// Type is BDS's name of the list.
func (PermissionLevel) Type() string { return EnumPermissionLevel }

// TimeSpec is a named time of day, from BDS's TimeSpec list.
type TimeSpec string

// Type is BDS's name of the list.
func (TimeSpec) Type() string { return EnumTimeSpec }

// FillMode is a fill mode, from BDS's FillMode list.
type FillMode string

// Type is BDS's name of the list.
func (FillMode) Type() string { return EnumFillMode }

// SetBlockMode is a setblock mode, from BDS's SetBlockMode list.
type SetBlockMode string

// Type is BDS's name of the list.
func (SetBlockMode) Type() string { return EnumSetBlockMode }

// ownWords are the lists Helix sends in an order of its own, and the ones the command list of BDS
// does not have.
var ownWords = map[string][]string{
	EnumDifficulty: {
		commandword.Peaceful, commandword.Easy, commandword.Normal, commandword.Hard, commandword.P,
		commandword.E, commandword.N, commandword.H,
	},
	EnumEffect: {
		effectname.Speed, effectname.Slowness, effectname.Haste, effectname.MiningFatigue, effectname.Strength,
		effectname.InstantHealth, effectname.InstantDamage, effectname.JumpBoost, effectname.Nausea,
		effectname.Regeneration, effectname.Resistance, effectname.FireResistance, effectname.WaterBreathing,
		effectname.Invisibility, effectname.Blindness, effectname.NightVision, effectname.Hunger,
		effectname.Weakness, effectname.Poison, effectname.Wither, effectname.HealthBoost,
		effectname.Absorption, effectname.Saturation, effectname.Levitation, effectname.FatalPoison,
		effectname.ConduitPower, effectname.SlowFalling, effectname.BadOmen, effectname.VillageHero,
		effectname.Darkness, effectname.TrialOmen, effectname.WindCharged, effectname.Weaving,
		effectname.Oozing, effectname.Infested, effectname.RaidOmen, effectname.BreathOfTheNautilus,
		effectname.Freezing,
	},
	EnumMirror: {
		commandword.None, commandword.X, commandword.Z, commandword.Xz,
	},
	EnumHudElement: {
		commandword.All, commandword.Paperdoll, commandword.Armor, commandword.Tooltips,
		commandword.TouchControls, commandword.Crosshair, commandword.Hotbar, commandword.Health,
		commandword.ProgressBar, commandword.Hunger, commandword.AirBubbles, commandword.HorseHealth,
		commandword.StatusEffects, commandword.ItemText,
	},
	EnumTimeSpec: {
		daytime.MarkerSunrise, daytime.MarkerDay, daytime.MarkerNoon,
		daytime.MarkerSunset, daytime.MarkerNight, daytime.MarkerMidnight,
	},
}

// vanillaWords are the words of every fixed list of BDS's commands, by the list's name, in the
// order they are sent. Read once.
var vanillaWords = sync.OnceValues(func() (map[string][]string, error) {
	enums, err := data.CommandEnums()
	if err != nil {
		return nil, fmt.Errorf("command: %w", err)
	}
	lists := make(map[string][]string, len(enums)+len(ownWords))
	for name, words := range enums {
		lists[string(name)] = words
	}
	maps.Copy(lists, ownWords)
	return lists, nil
})

// EnumWords are the words of one of BDS's lists, such as commandenum.StructureFeature, in the order
// they are sent and in a slice of the caller's own; none for a list only the server can fill.
func EnumWords(enumType string) []string {
	lists, _ := vanillaWords()
	return slices.Clone(lists[enumType])
}
