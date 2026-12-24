// Package gamerule holds the level's game rules: their names, limits and values, as BDS 1.26.70
// has them. A Rules is a plain value; the engine shares one behind an atomic pointer and swaps in
// a changed copy.
//
// API: advanced (the rules follow Minecraft versions).
package gamerule

import (
	"math"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/mcdb/leveldat"
)

// Rules are the values of every game rule.
type Rules struct {
	// CommandBlockOutput shows a command block's successful output to operators in chat; off, only the block keeps it.
	CommandBlockOutput bool
	// DoDayLightCycle lets days pass.
	DoDayLightCycle bool
	// DoEntityDrops lets broken entities such as minecarts and paintings leave their item.
	DoEntityDrops bool
	// DoFireTick lets fire spread and burn out and lava light it.
	DoFireTick bool
	// RecipesUnlock makes players unlock recipes before the recipe book shows them. Only the
	// client reads it: recipes are unlocked either way.
	RecipesUnlock bool
	// DoLimitedCrafting lets players craft only recipes they unlocked.
	DoLimitedCrafting bool
	// DoMobLoot lets mobs drop loot and experience.
	DoMobLoot bool
	// DoMobSpawning lets mobs spawn.
	DoMobSpawning bool
	// DoTileDrops lets broken blocks drop items and experience.
	DoTileDrops bool
	// DoWeatherCycle lets rain and thunder come and go.
	DoWeatherCycle bool
	// DrowningDamage lets drowning and suffocation hurt players.
	DrowningDamage bool
	// FallDamage lets falls hurt players.
	FallDamage bool
	// FireDamage lets fire, lava and hot blocks hurt players.
	FireDamage bool
	// KeepInventory keeps a dead player's items and experience.
	KeepInventory bool
	// MobGriefing lets mobs change blocks.
	MobGriefing bool
	// PVP lets players hurt each other.
	PVP bool
	// ShowCoordinates shows players their position.
	ShowCoordinates bool
	// PlayerWaypoints shows players on the locator bar: 0 off, 1 everyone.
	PlayerWaypoints int32
	// ShowDaysPlayed shows players the day count.
	ShowDaysPlayed bool
	// NaturalRegeneration lets a full hunger bar heal players.
	NaturalRegeneration bool
	// TNTExplodes lets TNT be lit and explode.
	TNTExplodes bool
	// SendCommandFeedback tells who runs a command of its success.
	SendCommandFeedback bool
	// MaxCommandChainLength is how many chain command blocks one run walks at most.
	MaxCommandChainLength int32
	// DoInsomnia lets phantoms come for players who do not sleep.
	DoInsomnia bool
	// CommandBlocksEnabled lets command blocks run; off, each one's success count goes to 0.
	CommandBlocksEnabled bool
	// RandomTickSpeed is how many random ticks each section of a chunk gets a tick.
	RandomTickSpeed int32
	// DoImmediateRespawn makes dead players respawn without the death screen.
	DoImmediateRespawn bool
	// ShowDeathMessages tells everyone how a player died.
	ShowDeathMessages bool
	// FunctionCommandLimit is how many commands one function runs at most.
	FunctionCommandLimit int32
	// SpawnRadius is how far around the world spawn a player without a bed respawns.
	SpawnRadius int32
	// ShowTags shows an item's can place on and can destroy lists.
	ShowTags bool
	// FreezeDamage lets powder snow hurt players.
	FreezeDamage bool
	// RespawnBlocksExplode lets beds and respawn anchors explode in the wrong dimension.
	RespawnBlocksExplode bool
	// ShowBorderEffect shows the particles of border blocks.
	ShowBorderEffect bool
	// ShowRecipeMessages tells players which recipes they unlocked.
	ShowRecipeMessages bool
	// PlayersSleepingPercentage is the share of players that must sleep to skip the night.
	PlayersSleepingPercentage int32
	// ProjectilesCanBreakBlocks lets projectiles shatter blocks such as decorated pots.
	ProjectilesCanBreakBlocks bool
	// TNTExplosionDropDecay makes TNT destroy some of the drops of the blocks it breaks.
	TNTExplosionDropDecay bool
	// InvisibleArmor lets players hide their armour.
	InvisibleArmor bool
}

// Rule is one game rule: how it is named and where Rules keeps it.
type Rule struct {
	// Name is the rule's name as clients are told it. Commands take it in any case.
	Name string
	// Bool is where a true or false rule's value is; nil for a number.
	Bool func(r *Rules) *bool
	// Int is where a number rule's value is; nil for true or false.
	Int func(r *Rules) *int32
	// Min and Max are the numbers the rule takes.
	Min, Max int32
	// Cheat is a rule players may not change while the world's cheats are off.
	Cheat bool
	// store is where level.dat keeps the value: a *bool or an *int32.
	store func(d *leveldat.Data) any
}

// locatorBar is the rule clients are told besides the real ones: BDS has no locatorbar key in
// level.dat and sent it on with playerWaypoints 1.
const locatorBar = "locatorbar"

// rules are the game rules in the order BDS lists and sends them.
var rules = []Rule{
	{Name: "commandBlockOutput", Cheat: true, Bool: func(r *Rules) *bool { return &r.CommandBlockOutput }, store: func(d *leveldat.Data) any { return &d.CommandBlockOutput }},
	{Name: "doDayLightCycle", Cheat: true, Bool: func(r *Rules) *bool { return &r.DoDayLightCycle }, store: func(d *leveldat.Data) any { return &d.DoDayLightCycle }},
	{Name: "doEntityDrops", Cheat: true, Bool: func(r *Rules) *bool { return &r.DoEntityDrops }, store: func(d *leveldat.Data) any { return &d.DoEntityDrops }},
	{Name: "doFireTick", Bool: func(r *Rules) *bool { return &r.DoFireTick }, store: func(d *leveldat.Data) any { return &d.DoFireTick }},
	{Name: "recipesUnlock", Bool: func(r *Rules) *bool { return &r.RecipesUnlock }, store: func(d *leveldat.Data) any { return &d.RecipesUnlock }},
	{Name: "doLimitedCrafting", Bool: func(r *Rules) *bool { return &r.DoLimitedCrafting }, store: func(d *leveldat.Data) any { return &d.DoLimitedCrafting }},
	{Name: "doMobLoot", Bool: func(r *Rules) *bool { return &r.DoMobLoot }, store: func(d *leveldat.Data) any { return &d.DoMobLoot }},
	{Name: "doMobSpawning", Cheat: true, Bool: func(r *Rules) *bool { return &r.DoMobSpawning }, store: func(d *leveldat.Data) any { return &d.DoMobSpawning }},
	{Name: "doTileDrops", Bool: func(r *Rules) *bool { return &r.DoTileDrops }, store: func(d *leveldat.Data) any { return &d.DoTileDrops }},
	{Name: "doWeatherCycle", Cheat: true, Bool: func(r *Rules) *bool { return &r.DoWeatherCycle }, store: func(d *leveldat.Data) any { return &d.DoWeatherCycle }},
	{Name: "drowningDamage", Cheat: true, Bool: func(r *Rules) *bool { return &r.DrowningDamage }, store: func(d *leveldat.Data) any { return &d.DrowningDamage }},
	{Name: "fallDamage", Cheat: true, Bool: func(r *Rules) *bool { return &r.FallDamage }, store: func(d *leveldat.Data) any { return &d.FallDamage }},
	{Name: "fireDamage", Cheat: true, Bool: func(r *Rules) *bool { return &r.FireDamage }, store: func(d *leveldat.Data) any { return &d.FireDamage }},
	{Name: "keepInventory", Cheat: true, Bool: func(r *Rules) *bool { return &r.KeepInventory }, store: func(d *leveldat.Data) any { return &d.KeepInventory }},
	{Name: "mobGriefing", Cheat: true, Bool: func(r *Rules) *bool { return &r.MobGriefing }, store: func(d *leveldat.Data) any { return &d.MobGriefing }},
	{Name: "pvp", Bool: func(r *Rules) *bool { return &r.PVP }, store: func(d *leveldat.Data) any { return &d.PVP }},
	{Name: "showCoordinates", Bool: func(r *Rules) *bool { return &r.ShowCoordinates }, store: func(d *leveldat.Data) any { return &d.ShowCoordinates }},
	{Name: ruleWaypoints, Int: func(r *Rules) *int32 { return &r.PlayerWaypoints }, Min: math.MinInt32, Max: math.MaxInt32, store: func(d *leveldat.Data) any { return &d.PlayerWaypoints }},
	{Name: "showDaysPlayed", Bool: func(r *Rules) *bool { return &r.ShowDaysPlayed }, store: func(d *leveldat.Data) any { return &d.ShowDaysPlayed }},
	{Name: "naturalRegeneration", Bool: func(r *Rules) *bool { return &r.NaturalRegeneration }, store: func(d *leveldat.Data) any { return &d.NaturalRegeneration }},
	{Name: "tntExplodes", Bool: func(r *Rules) *bool { return &r.TNTExplodes }, store: func(d *leveldat.Data) any { return &d.TNTExplodes }},
	{Name: "sendCommandFeedback", Cheat: true, Bool: func(r *Rules) *bool { return &r.SendCommandFeedback }, store: func(d *leveldat.Data) any { return &d.SendCommandFeedback }},
	{Name: "maxCommandChainLength", Cheat: true, Int: func(r *Rules) *int32 { return &r.MaxCommandChainLength }, Min: math.MinInt32, Max: math.MaxInt32, store: func(d *leveldat.Data) any { return &d.MaxCommandChainLength }},
	{Name: "doInsomnia", Cheat: true, Bool: func(r *Rules) *bool { return &r.DoInsomnia }, store: func(d *leveldat.Data) any { return &d.DoInsomnia }},
	{Name: "commandBlocksEnabled", Cheat: true, Bool: func(r *Rules) *bool { return &r.CommandBlocksEnabled }, store: func(d *leveldat.Data) any { return &d.CommandBlocksEnabled }},
	{Name: "randomTickSpeed", Cheat: true, Int: func(r *Rules) *int32 { return &r.RandomTickSpeed }, Min: 0, Max: 4096, store: func(d *leveldat.Data) any { return &d.RandomTickSpeed }},
	{Name: "doImmediateRespawn", Bool: func(r *Rules) *bool { return &r.DoImmediateRespawn }, store: func(d *leveldat.Data) any { return &d.DoImmediateRespawn }},
	{Name: "showDeathMessages", Bool: func(r *Rules) *bool { return &r.ShowDeathMessages }, store: func(d *leveldat.Data) any { return &d.ShowDeathMessages }},
	{Name: "functionCommandLimit", Cheat: true, Int: func(r *Rules) *int32 { return &r.FunctionCommandLimit }, Min: 0, Max: 10000, store: func(d *leveldat.Data) any { return &d.FunctionCommandLimit }},
	{Name: "spawnRadius", Int: func(r *Rules) *int32 { return &r.SpawnRadius }, Min: 0, Max: 128, store: func(d *leveldat.Data) any { return &d.SpawnRadius }},
	{Name: "showTags", Bool: func(r *Rules) *bool { return &r.ShowTags }, store: func(d *leveldat.Data) any { return &d.ShowTags }},
	{Name: "freezeDamage", Cheat: true, Bool: func(r *Rules) *bool { return &r.FreezeDamage }, store: func(d *leveldat.Data) any { return &d.FreezeDamage }},
	{Name: "respawnBlocksExplode", Bool: func(r *Rules) *bool { return &r.RespawnBlocksExplode }, store: func(d *leveldat.Data) any { return &d.RespawnBlocksExplode }},
	{Name: "showBorderEffect", Cheat: true, Bool: func(r *Rules) *bool { return &r.ShowBorderEffect }, store: func(d *leveldat.Data) any { return &d.ShowBorderEffect }},
	{Name: "showRecipeMessages", Bool: func(r *Rules) *bool { return &r.ShowRecipeMessages }, store: func(d *leveldat.Data) any { return &d.ShowRecipeMessages }},
	{Name: "playersSleepingPercentage", Int: func(r *Rules) *int32 { return &r.PlayersSleepingPercentage }, Min: math.MinInt32, Max: math.MaxInt32, store: func(d *leveldat.Data) any { return &d.PlayersSleepingPercentage }},
	{Name: "projectilesCanBreakBlocks", Bool: func(r *Rules) *bool { return &r.ProjectilesCanBreakBlocks }, store: func(d *leveldat.Data) any { return &d.ProjectilesCanBreakBlocks }},
	{Name: "tntExplosionDropDecay", Bool: func(r *Rules) *bool { return &r.TNTExplosionDropDecay }, store: func(d *leveldat.Data) any { return &d.TNTExplosionDropDecay }},
	{Name: "invisibleArmor", Bool: func(r *Rules) *bool { return &r.InvisibleArmor }, store: func(d *leveldat.Data) any { return &d.InvisibleArmor }},
}

// byName finds a rule by its lower case name.
var byName = func() map[string]*Rule {
	m := make(map[string]*Rule, len(rules))
	for i := range rules {
		m[strings.ToLower(rules[i].Name)] = &rules[i]
	}
	return m
}()

// Find returns the rule called name, in any case.
func Find(name string) (*Rule, bool) {
	if r, ok := byName[name]; ok {
		return r, true
	}
	r, ok := byName[strings.ToLower(name)]
	return r, ok
}

// Load reads the rules level.dat keeps.
func Load(d *leveldat.Data) Rules {
	var r Rules
	for i := range rules {
		switch v := rules[i].store(d).(type) {
		case *bool:
			*rules[i].Bool(&r) = *v
		case *int32:
			*rules[i].Int(&r) = *v
		}
	}
	return r
}

// Save puts the rules into level.dat.
func (r Rules) Save(d *leveldat.Data) {
	for i := range rules {
		switch v := rules[i].store(d).(type) {
		case *bool:
			*v = *rules[i].Bool(&r)
		case *int32:
			*v = *rules[i].Int(&r)
		}
	}
}

// ruleWaypoints is the rule that is a number to clients and a word in commands.
const ruleWaypoints = "playerWaypoints"

// Text is the rule's value in r as commands write it.
func (u *Rule) Text(r *Rules) string {
	switch {
	case u.Bool != nil:
		return strconv.FormatBool(*u.Bool(r))
	case u.Name == ruleWaypoints && *u.Int(r) == 0:
		return commandword.Off
	case u.Name == ruleWaypoints:
		return commandword.Everyone
	}
	return strconv.Itoa(int(*u.Int(r)))
}

// packet is the rule's value in r as clients are told it.
func (u *Rule) packet(r *Rules) protocol.GameRule {
	if u.Bool != nil {
		return protocol.GameRule{Name: u.Name, CanBeModifiedByPlayer: true, Value: *u.Bool(r)}
	}
	return protocol.GameRule{Name: u.Name, CanBeModifiedByPlayer: true, Value: uint32(*u.Int(r))} //nolint:gosec // sent as its bits
}

// Packet is every rule as a joining client is told them, in BDS's order.
func (r Rules) Packet() []protocol.GameRule {
	out := make([]protocol.GameRule, 0, len(rules)+1)
	for i := range rules {
		out = append(out, rules[i].packet(&r))
		if rules[i].Name == ruleWaypoints {
			out = append(out, protocol.GameRule{Name: locatorBar, CanBeModifiedByPlayer: true, Value: r.PlayerWaypoints != 0})
		}
	}
	return out
}

// Changed is the rules of r that differ from old, as clients are told a change.
func (r Rules) Changed(old Rules) []protocol.GameRule {
	var out []protocol.GameRule
	for i := range rules {
		if v := rules[i].packet(&r); v.Value != rules[i].packet(&old).Value {
			out = append(out, v)
		}
	}
	return out
}

// List is every rule and its value as /gamerule tells them; without cheats, only the rules that
// can be changed then.
func (r Rules) List(cheats bool) string {
	parts := make([]string, 0, len(rules)+1)
	for i := range rules {
		if rules[i].Cheat && !cheats {
			continue
		}
		parts = append(parts, rules[i].Name+" = "+rules[i].Text(&r))
		if rules[i].Name == ruleWaypoints {
			parts = append(parts, locatorBar+" = "+strconv.FormatBool(r.PlayerWaypoints != 0))
		}
	}
	return strings.Join(parts, ", ")
}
