package level

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"

	"github.com/helix-bedrock/world/mcdb/leveldat"
)

// Values of level.dat's GameType, the world's default game mode.
const (
	// gameTypeSurvival is a survival world.
	gameTypeSurvival = 0
	// GameTypeCreative is a creative world.
	GameTypeCreative = 1
	// GeneratorFlat is level.dat's Generator of a flat world.
	GeneratorFlat = 2
	// PermissionOperator is level.dat's playerPermissionsLevel when everyone joins as an operator.
	PermissionOperator = 2
	// EditorProject is level.dat's editorWorldType of a project of the editor.
	EditorProject = 1
	// BehaviorPacksFile lists, in a world's folder, the behaviour packs it uses.
	BehaviorPacksFile = "world_behavior_packs.json"
)

// achievementRepair is the first version whose worlds keep having lost their achievements: one
// that lost them and was last opened before it gets them back once, unless something in it still
// speaks against that (see achievementsRepairable).
var achievementRepair = []int32{1, 26, 60}

// OpenAchievements decides at the start of the server whether the world can still give
// achievements, as BDS does when it loads one: a world that was last saved with cheats on or
// whose default game mode is creative loses them for good, which level.dat keeps under
// hasBeenLoadedInCreative. Older versions took them from worlds that had done nothing wrong, so
// one last opened before achievementRepair gets them back if achievementsRepairable says so. dir is
// the world's folder. A new world starts without cheats and in survival; Helix makes new worlds
// creative otherwise. It reports whether the world gives achievements.
func OpenAchievements(ldat *leveldat.Data, dir string, isNew bool) bool {
	if isNew {
		ldat.CheatsEnabled, ldat.CommandsEnabled, ldat.HasBeenLoadedInCreative = false, false, false
		ldat.GameType = gameTypeSurvival
	}
	if ldat.HasBeenLoadedInCreative && achievementsRepairable(ldat) && !hasBehaviorPacks(dir) {
		ldat.HasBeenLoadedInCreative = false
	}
	if ldat.CommandsEnabled || ldat.GameType == GameTypeCreative {
		ldat.HasBeenLoadedInCreative = true
	}
	return !ldat.HasBeenLoadedInCreative
}

// achievementsRepairable reports whether a world that lost its achievements gets them back: it was
// last opened by a version before achievementRepair and nothing in level.dat shows that it was not
// played as a plain survival world.
func achievementsRepairable(ldat *leveldat.Data) bool {
	if slices.Compare(ldat.LastOpenedWithVersion, achievementRepair) >= 0 {
		return false
	}
	for _, v := range ldat.Experiments {
		if on, ok := v.(uint8); !ok || on != 0 {
			return false
		}
	}
	return ldat.GameType != GameTypeCreative && ldat.Generator != GeneratorFlat && !ldat.CommandsEnabled && !ldat.CheatsEnabled &&
		ldat.PlayerPermissionsLevel != PermissionOperator && ldat.Abilities.PlayerPermissionsLevel != PermissionOperator &&
		ldat.EditorWorldType != EditorProject
}

// hasBehaviorPacks reports whether the world in the folder dir uses behaviour packs. A list that
// cannot be read counts as one with packs.
func hasBehaviorPacks(dir string) bool {
	list, err := os.ReadFile(filepath.Join(dir, BehaviorPacksFile)) //nolint:gosec // the server's own world folder
	if os.IsNotExist(err) {
		return false
	}
	list = bytes.TrimSpace(list)
	return err != nil || len(list) > 0 && !bytes.Equal(list, []byte("[]"))
}
