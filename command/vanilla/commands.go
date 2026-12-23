// Package vanilla holds Helix's built-in commands, the ones BDS has, one file each. They
// use only the public player and command APIs, as a plugin would, and Register puts them
// on a Setup. A plugin turns one off with player.Commands(setup).Remove("give"), or
// replaces it by registering its own command of the same name.
package vanilla

import (
	"slices"
	"strconv"
	"sync"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// Owner is who the built-in commands are registered for.
const Owner = "minecraft"

// all are the built-in commands.
var all = []command.Spec{
	give,
	clearSpec,
	teleport,
	executeSpec,
	weatherSpec,
	toggleDownfall,
	fog,
	summon,
	effectSpec,
	kill,
	msgSpec,
	difficultySpec,
	timeSpec,
	particleCmd,
	gameModeSpec,
	structureSpec,
	opSpec,
	deopSpec,
	permissionSpec,
	eventSpec,
	scoreboardSpec,
	tellrawSpec,
	titlerawSpec,
	locateSpec,
	setBlockSpec,
	fillSpec,
	cloneSpec,
	testForSpec,
	testForBlockSpec,
	testForBlocksSpec,
	gameRuleSpec,
	dayLockSpec,
	tagSpec,
	titleSpec,
	saySpec,
	meSpec,
	listSpec,
	kickSpec,
	stopSpec,
	saveSpec,
	setMaxPlayersSpec,
	changeSettingSpec,
	lootSpec,
	mobEventSpec,
	tickingAreaSpec,
	musicSpec,
	playSoundSpec,
	stopSoundSpec,
	hudSpec,
	cameraShakeSpec,
	playAnimationSpec,
	xpSpec,
	enchantSpec,
	recipeSpec,
	placeSpec,
	damageSpec,
	replaceItemSpec,
	inputPermissionSpec,
	transferSpec,
	spawnPointSpec,
	clearSpawnPointSpec,
	setWorldSpawnSpec,
	rideSpec,
	spreadPlayersSpec,
}

// withoutCheats are the commands players may run while the world's cheats are off, as BDS marks
// them.
var withoutCheats = map[string]bool{
	"deop": true, "gamerule": true, "kick": true, "list": true, "me": true, "msg": true, "op": true,
	"permission": true, "say": true, "tellraw": true,
}

// Register puts every built-in command on a Setup.
func Register(s *player.Setup) error {
	for _, spec := range all {
		spec.Cheat = !withoutCheats[spec.Name]
		if err := player.Commands(s).Add(Owner, spec); err != nil {
			return err
		}
	}
	return nil
}

// inRange checks a number against BDS's limits, failing with its message.
func inRange(out *command.Output, v, lo, hi int32) bool {
	switch {
	case v < lo:
		out.Fail("commands.generic.num.tooSmall", strconv.Itoa(int(v)), strconv.Itoa(int(lo)))
		return false
	case v > hi:
		out.Fail("commands.generic.num.tooBig", strconv.Itoa(int(v)), strconv.Itoa(int(hi)))
		return false
	}
	return true
}

// targetsOr is the targets given, or the runner when none were.
func targetsOr(src command.Source, given command.Optional[command.Targets]) []command.Target {
	if given.Set {
		return given.Value.List
	}
	if p, ok := player.SourcePlayer(src); ok {
		return []command.Target{p}
	}
	return nil
}

// players are the players among the targets.
func players(targets []command.Target) []*player.Player {
	var out []*player.Player
	for _, t := range targets {
		if p, ok := t.(*player.Player); ok {
			out = append(out, p)
		}
	}
	return out
}

// onlyPlayers is the targets of a command that takes only players: false, with BDS's line told,
// when there is none or one is not a player.
func onlyPlayers(out *command.Output, targets []command.Target) ([]*player.Player, bool) {
	if len(targets) == 0 {
		out.Fail(command.KeyNoTarget)
		return nil, false
	}
	list := players(targets)
	if len(list) != len(targets) {
		out.Fail("commands.generic.targetNotPlayer")
		return nil, false
	}
	return list, true
}

// floatInRange checks a number with decimals against BDS's limits, failing with its message.
func floatInRange(out *command.Output, v, lo, hi float32) bool {
	switch {
	case v < lo:
		out.Fail("commands.generic.num.tooSmall", twoDecimals(v), twoDecimals(lo))
		return false
	case v > hi:
		out.Fail("commands.generic.num.tooBig", twoDecimals(v), twoDecimals(hi))
		return false
	}
	return true
}

// twoDecimals writes a number as BDS's messages do.
func twoDecimals(v float32) string { return strconv.FormatFloat(float64(v), 'f', 2, 32) }

// onEach runs fn on every target, failing with BDS's line when there is none. One on the
// runner's own region runs at once and is answered in the output; one elsewhere runs on its own
// region's next tick, and a player who ran the command is told the line then (another source
// gets none) and counts as a success already (runLater). fn gives the line, a success or not; an
// empty key gives no line.
func onEach(src command.Source, out *command.Output, targets []*player.Player, fn func(p *player.Player) (key string, params []string, ok bool)) {
	if len(targets) == 0 {
		out.Fail(command.KeyNoTarget)
		return
	}
	runner, isPlayer := player.SourcePlayer(src)
	for _, p := range targets {
		if player.RunsOn(src, p) {
			switch key, params, ok := fn(p); {
			case key == "":
			case ok:
				out.Success(key, params...)
			default:
				out.Fail(key, params...)
			}
			continue
		}
		runLater(out, p, func(t command.Target) {
			p := t.(*player.Player)
			if key, params, ok := fn(p); key != "" && isPlayer && (!ok || p.Host().GameRules().SendCommandFeedback) {
				runner.Run(func(r *player.Player) { r.MessageTranslated(key, params...) })
			}
		})
	}
}

// enumLists reads the lists of the vanilla enums that are game data, once. A list helix-data does
// not have is empty, and its command then refuses every word.
var enumLists = sync.OnceValue(func() map[data.CommandEnum][]string {
	lists := map[data.CommandEnum][]string{}
	for _, e := range [...]data.CommandEnum{
		data.EnumFeatures, data.EnumFeatureRules, data.EnumDamageCauses, data.EnumInputPermissions, data.EnumStructures,
	} {
		lists[e], _ = e.Values()
	}
	return lists
})

// enumWords are the words of an enum of enumLists in BDS's order, in a slice of the caller's own.
func enumWords(e data.CommandEnum) []string { return slices.Clone(enumLists()[e]) }
