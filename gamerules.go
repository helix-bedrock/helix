package helix

import (
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/mcdb/leveldat"
)

// gameRules are level.dat's game rules as the client is told them at join: the names,
// order and value types of the StartGame BDS 1.26.70.3 sent in a captured join.
func gameRules(d *leveldat.Data) []protocol.GameRule {
	return []protocol.GameRule{
		{Name: "commandBlockOutput", CanBeModifiedByPlayer: true, Value: d.CommandBlockOutput},
		{Name: "doDayLightCycle", CanBeModifiedByPlayer: true, Value: d.DoDayLightCycle},
		{Name: "doEntityDrops", CanBeModifiedByPlayer: true, Value: d.DoEntityDrops},
		{Name: "doFireTick", CanBeModifiedByPlayer: true, Value: d.DoFireTick},
		{Name: "recipesUnlock", CanBeModifiedByPlayer: true, Value: d.RecipesUnlock},
		{Name: "doLimitedCrafting", CanBeModifiedByPlayer: true, Value: d.DoLimitedCrafting},
		{Name: "doMobLoot", CanBeModifiedByPlayer: true, Value: d.DoMobLoot},
		{Name: "doMobSpawning", CanBeModifiedByPlayer: true, Value: d.DoMobSpawning},
		{Name: "doTileDrops", CanBeModifiedByPlayer: true, Value: d.DoTileDrops},
		{Name: "doWeatherCycle", CanBeModifiedByPlayer: true, Value: d.DoWeatherCycle},
		{Name: "drowningDamage", CanBeModifiedByPlayer: true, Value: d.DrowningDamage},
		{Name: "fallDamage", CanBeModifiedByPlayer: true, Value: d.FallDamage},
		{Name: "fireDamage", CanBeModifiedByPlayer: true, Value: d.FireDamage},
		{Name: "keepInventory", CanBeModifiedByPlayer: true, Value: d.KeepInventory},
		{Name: "mobGriefing", CanBeModifiedByPlayer: true, Value: d.MobGriefing},
		{Name: "pvp", CanBeModifiedByPlayer: true, Value: d.PVP},
		{Name: "showCoordinates", CanBeModifiedByPlayer: true, Value: d.ShowCoordinates},
		{Name: "playerWaypoints", CanBeModifiedByPlayer: true, Value: uint32(d.PlayerWaypoints)}, //nolint:gosec // game rule values are small
		// BDS keeps no locatorbar key in level.dat; it sent locatorbar on with playerWaypoints 1.
		{Name: "locatorbar", CanBeModifiedByPlayer: true, Value: d.PlayerWaypoints != 0},
		{Name: "showDaysPlayed", CanBeModifiedByPlayer: true, Value: d.ShowDaysPlayed},
		{Name: "naturalRegeneration", CanBeModifiedByPlayer: true, Value: d.NaturalRegeneration},
		{Name: "tntExplodes", CanBeModifiedByPlayer: true, Value: d.TNTExplodes},
		{Name: "sendCommandFeedback", CanBeModifiedByPlayer: true, Value: d.SendCommandFeedback},
		{Name: "maxCommandChainLength", CanBeModifiedByPlayer: true, Value: uint32(d.MaxCommandChainLength)}, //nolint:gosec // game rule values are small
		{Name: "doInsomnia", CanBeModifiedByPlayer: true, Value: d.DoInsomnia},
		{Name: "commandBlocksEnabled", CanBeModifiedByPlayer: true, Value: d.CommandBlocksEnabled},
		{Name: "randomTickSpeed", CanBeModifiedByPlayer: true, Value: uint32(d.RandomTickSpeed)}, //nolint:gosec // game rule values are small
		{Name: "doImmediateRespawn", CanBeModifiedByPlayer: true, Value: d.DoImmediateRespawn},
		{Name: "showDeathMessages", CanBeModifiedByPlayer: true, Value: d.ShowDeathMessages},
		{Name: "functionCommandLimit", CanBeModifiedByPlayer: true, Value: uint32(d.FunctionCommandLimit)}, //nolint:gosec // game rule values are small
		{Name: "spawnRadius", CanBeModifiedByPlayer: true, Value: uint32(d.SpawnRadius)},                   //nolint:gosec // game rule values are small
		{Name: "showTags", CanBeModifiedByPlayer: true, Value: d.ShowTags},
		{Name: "freezeDamage", CanBeModifiedByPlayer: true, Value: d.FreezeDamage},
		{Name: "respawnBlocksExplode", CanBeModifiedByPlayer: true, Value: d.RespawnBlocksExplode},
		{Name: "showBorderEffect", CanBeModifiedByPlayer: true, Value: d.ShowBorderEffect},
		{Name: "showRecipeMessages", CanBeModifiedByPlayer: true, Value: d.ShowRecipeMessages},
		{Name: "playersSleepingPercentage", CanBeModifiedByPlayer: true, Value: uint32(d.PlayersSleepingPercentage)}, //nolint:gosec // game rule values are small
		{Name: "projectilesCanBreakBlocks", CanBeModifiedByPlayer: true, Value: d.ProjectilesCanBreakBlocks},
		{Name: "tntExplosionDropDecay", CanBeModifiedByPlayer: true, Value: d.TNTExplosionDropDecay},
		{Name: "invisibleArmor", CanBeModifiedByPlayer: true, Value: d.InvisibleArmor},
	}
}
