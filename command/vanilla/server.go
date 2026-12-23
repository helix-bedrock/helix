package vanilla

import (
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// stopSpec is /stop, the console's: a normal shutdown.
var stopSpec = command.Spec{
	Name: "stop", Description: "commands.stop.description", Permission: command.Owner,
	Overloads: []command.Runnable{stopServer{}},
}

// saveSpec is /save, the console's: for backups while the server runs.
var saveSpec = command.Spec{
	Name: "save", Description: "commands.save.description", Permission: command.Owner,
	Overloads: []command.Runnable{save{}},
}

// setMaxPlayersSpec is /setmaxplayers.
var setMaxPlayersSpec = command.Spec{
	Name: "setmaxplayers", Description: "commands.setmaxplayers.description", Permission: command.Host,
	Overloads: []command.Runnable{setMaxPlayers{}},
}

// changeSettingSpec is /changesetting, the console's.
var changeSettingSpec = command.Spec{
	Name: "changesetting", Description: "commands.change-setting.description", Permission: command.Owner,
	Overloads: []command.Runnable{changeCheats{}, changeDifficulty{}, changeDifficultyNumber{}},
}

// stopServer is /stop.
type stopServer struct{}

// Run disconnects everyone, saves the world and ends the server. As BDS, nothing is answered.
func (stopServer) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	if !h.StopServer() {
		out.Fail("commands.generic.exception")
		return
	}
	out.Succeed()
}

// saveMode is BDS's SaveMode list.
type saveMode string

// The words of SaveMode.
const (
	saveHold   saveMode = "hold"
	saveResume saveMode = "resume"
	saveQuery  saveMode = "query"
)

// Type is the list's name in BDS.
func (saveMode) Type() string { return "SaveMode" }

// Options are the list's words.
func (saveMode) Options(command.Source) []string {
	return []string{string(saveHold), string(saveResume), string(saveQuery)}
}

// save is /save <hold|resume|query>.
type save struct {
	Mode saveMode
}

// Run holds the world's files still for a copy, lists them once they are ready, or lets go of
// them.
func (c save) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	w := h.Saves()
	if w == nil {
		out.Fail("commands.save-all.error")
		return
	}
	switch c.Mode {
	case saveHold:
		if err := w.Hold(); err != nil {
			out.Fail("commands.generic.running")
			return
		}
		out.Success("commands.save.start")
	case saveResume:
		if !w.Resume() {
			out.Fail(keySaveNotDone)
			return
		}
		out.Success("commands.save-on.success")
	case saveQuery:
		tellSaved(w, out)
	}
}

// keySaveNotDone is /save resume and query with no files held, or not yet.
const keySaveNotDone = "commands.save-on.notDone"

// tellSaved answers /save query: the held files and their sizes.
func tellSaved(w player.WorldSaver, out *command.Output) {
	switch files, ready, err := w.Files(); {
	case err != nil:
		out.Fail("commands.save-all.error")
	case !ready:
		out.Fail(keySaveNotDone)
	default:
		out.Success("commands.save-all.success")
		out.Print(strings.Join(files, ", "))
	}
}

// setMaxPlayers is /setmaxplayers <maxPlayers>.
type setMaxPlayers struct {
	MaxPlayers int32 `cmd:"maxPlayers"`
}

// Run changes how many players may be online until the server stops.
func (c setMaxPlayers) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	n, bound := h.SetMaxPlayers(int(c.MaxPlayers))
	out.Success("commands.setmaxplayers.success", strconv.Itoa(n))
	switch {
	case bound < 0:
		out.Success("commands.setmaxplayers.success.lowerbound")
	case bound > 0:
		out.Success("commands.setmaxplayers.success.upperbound")
	}
}

// settingAllowCheats and settingDifficulty are the settings /changesetting changes.
const (
	settingAllowCheats = "allow-cheats"
	settingDifficulty  = "difficulty"
)

// boolSetting is BDS's BoolSettingName list.
type boolSetting string

// Type is the list's name in BDS.
func (boolSetting) Type() string { return "BoolSettingName" }

// Options is the one setting.
func (boolSetting) Options(command.Source) []string { return []string{settingAllowCheats} }

// difficultySetting is BDS's DifficultySettingName list.
type difficultySetting string

// Type is the list's name in BDS.
func (difficultySetting) Type() string { return "DifficultySettingName" }

// Options is the one setting.
func (difficultySetting) Options(command.Source) []string { return []string{settingDifficulty} }

// changeCheats is /changesetting allow-cheats <true|false>.
type changeCheats struct {
	Setting boolSetting
	Value   bool
}

// changeDifficulty is /changesetting difficulty <name>.
type changeDifficulty struct {
	Setting difficultySetting
	Value   command.Difficulty
}

// changeDifficultyNumber is /changesetting difficulty <0-3>.
type changeDifficultyNumber struct {
	Setting difficultySetting
	Value   int32
}

// keySettingChanged is a changed setting (param: its name).
const keySettingChanged = "commands.change-setting.success"

// Run turns the world's cheats on or off.
func (c changeCheats) Run(src command.Source, out *command.Output) {
	if h, ok := hostOf(src, out); ok {
		h.SetCheats(c.Value)
		out.Success(keySettingChanged, settingAllowCheats)
	}
}

// Run sets the difficulty by name or its first letter.
func (c changeDifficulty) Run(src command.Source, out *command.Output) {
	d, ok := difficultyOf(c.Value)
	if !ok {
		out.Fail("commands.generic.syntax", "", string(c.Value), "")
		return
	}
	changeDifficultyNumber{Setting: c.Setting, Value: d}.Run(src, out)
}

// Run sets the difficulty by number.
func (c changeDifficultyNumber) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok || !inRange(out, c.Value, 0, 3) {
		return
	}
	h.SetDifficulty(c.Value)
	out.Success(keySettingChanged, settingDifficulty)
}
