package helix

import "github.com/helix-bedrock/world/mcdb/leveldat"

// Values of level.dat's GameType, the world's default game mode.
const (
	// gameTypeSurvival is a survival world.
	gameTypeSurvival = 0
	// gameTypeCreative is a creative world.
	gameTypeCreative = 1
)

// openAchievements decides at the start of the server whether the world can still give
// achievements, as BDS does when it loads one: a world that was last saved with cheats on, whose
// default game mode is creative or that belongs to the editor loses them for good, which
// level.dat keeps under hasBeenLoadedInCreative. A new world starts
// without cheats and in survival; Helix makes new worlds creative otherwise.
// With the achievements setting off nothing is looked at and nothing is written.
func (s *Server) openAchievements(ldat *leveldat.Data, isNew bool) {
	if !s.conf.Achievements {
		return
	}
	if isNew {
		ldat.CheatsEnabled, ldat.CommandsEnabled, ldat.HasBeenLoadedInCreative = false, false, false
		ldat.GameType = gameTypeSurvival
	}
	if ldat.CommandsEnabled || ldat.GameType == gameTypeCreative || ldat.EditorWorldType != 0 {
		ldat.HasBeenLoadedInCreative = true
	}
	if ldat.HasBeenLoadedInCreative {
		s.log.Warn("This world gives no achievements: it has had cheats on, was creative or belongs to the editor. Only a world that never was can give them", "world", ldat.LevelName)
		return
	}
	s.level.Achievements = true
	if s.conf.AllowCheats {
		s.log.Info("Players cannot run cheat commands, because achievements are on")
	}
}
