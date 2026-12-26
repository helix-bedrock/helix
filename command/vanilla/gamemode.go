package vanilla

import (
	"strconv"

	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// /gamemode <mode> [player] and /gamemode <number> [player]: sets players' game mode, the
// runner's when no player is named. The number form takes survival, creative, adventure and
// default (0, 1, 2, 5); spectator only by name. Each target is told "gameMode.changed", and the
// runner "commands.gamemode.success.self" for itself or "commands.gamemode.success.other".
// BDS tells a target before its mode changes; Helix once it has, as a GameModeEvent listener
// may refuse it, which gives no line, or give another mode, which the lines then name.

var gameModeSpec = command.Spec{
	Name: commandname.Gamemode, Permission: command.GameDirectors,
	Overloads: []command.Runnable{gameModeByName{}, gameModeByNumber{}},
}

// gameModeByName is /gamemode <name> [player].
type gameModeByName struct {
	GameMode command.GameMode
	Player   command.Optional[command.Targets]
}

// gameModeByNumber is /gamemode <number> [player].
type gameModeByNumber struct {
	GameMode int32
	Player   command.Optional[command.Targets]
}

// gameModes are the game modes by name and first letter.
var gameModes = map[command.GameMode]int32{
	"survival": player.GameModeSurvival, "s": player.GameModeSurvival,
	"creative": player.GameModeCreative, "c": player.GameModeCreative,
	"adventure": player.GameModeAdventure, "a": player.GameModeAdventure,
	"default": player.GameModeDefault, "d": player.GameModeDefault,
	"spectator": player.GameModeSpectator,
}

// gameModeNames are the game modes' names in the world settings' words.
var gameModeNames = map[int32]string{
	player.GameModeSurvival:  clientText + messagekey.CreateWorldScreenGameModeSurvival,
	player.GameModeCreative:  clientText + messagekey.CreateWorldScreenGameModeCreative,
	player.GameModeAdventure: clientText + messagekey.CreateWorldScreenGameModeAdventure,
	player.GameModeDefault:   clientText + messagekey.CreateWorldScreenGameModeServerDefault,
	player.GameModeSpectator: clientText + messagekey.CreateWorldScreenGameModeSpectator,
}

// Run sets the game mode by name or first letter.
func (c gameModeByName) Run(src command.Source, out *command.Output) {
	mode, ok := gameModes[c.GameMode]
	if !ok {
		out.Fail(command.KeySyntax, "", string(c.GameMode), "")
		return
	}
	setGameMode(src, out, mode, c.Player)
}

// Run sets the game mode by number.
func (c gameModeByNumber) Run(src command.Source, out *command.Output) {
	switch c.GameMode {
	case player.GameModeSurvival, player.GameModeCreative, player.GameModeAdventure, player.GameModeDefault:
		setGameMode(src, out, c.GameMode, c.Player)
	default:
		out.Fail(command.KeyInvalidMode, strconv.Itoa(int(c.GameMode)))
	}
}

// setGameMode gives each target the game mode.
func setGameMode(src command.Source, out *command.Output, mode int32, who command.Optional[command.Targets]) {
	list, ok := onlyPlayers(out, targetsOr(src, who))
	if !ok {
		return
	}
	runner, _ := player.SourcePlayer(src)
	onEach(src, out, list, func(p *player.Player) (string, []string, bool) {
		if !p.SetGameMode(mode) {
			return "", nil, false
		}
		name := gameModeName(p, mode)
		p.TellChanged(messagekey.GameModeChanged, name)
		if p == runner {
			return messagekey.CommandsGamemodeSuccessSelf, []string{name}, true
		}
		return messagekey.CommandsGamemodeSuccessOther, []string{name, p.Name()}, true
	})
}

// gameModeName names the game mode the player got for the one asked: another when a
// GameModeEvent listener gave it.
func gameModeName(p *player.Player, asked int32) string {
	got := p.GameMode()
	if asked == player.GameModeDefault && got == int32(p.Host().DefaultGameMode()) { //nolint:gosec // a game mode
		got = asked
	}
	return gameModeNames[got]
}
