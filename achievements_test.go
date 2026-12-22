package helix

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/helix-bedrock/world/mcdb/leveldat"
)

// TestOpenAchievements checks which worlds give achievements when they are opened, and which of
// those that lost them get them back.
func TestOpenAchievements(t *testing.T) {
	for _, c := range []struct {
		// name is the case, change what is special about a survival world last opened with 1.26.70.
		name   string
		change func(l *leveldat.Data)
		// packs is what its list of behaviour packs holds, "" for no list.
		packs string
		want  bool
	}{
		{"plain", func(*leveldat.Data) {}, "", true},
		{"cheats", func(l *leveldat.Data) { l.CommandsEnabled = true }, "", false},
		{"creative", func(l *leveldat.Data) { l.GameType = gameTypeCreative }, "", false},
		{"editor", func(l *leveldat.Data) { l.EditorWorldType = editorProject }, "", true},
		{"lost", func(l *leveldat.Data) { l.HasBeenLoadedInCreative = true }, "", false},
		{"lost long ago", lostLongAgo(func(*leveldat.Data) {}), "[]", true},
		{"lost long ago, flat", lostLongAgo(func(l *leveldat.Data) { l.Generator = generatorFlat }), "", false},
		{"lost long ago, cheats", lostLongAgo(func(l *leveldat.Data) { l.CheatsEnabled = true }), "", false},
		{"lost long ago, operators", lostLongAgo(func(l *leveldat.Data) { l.PlayerPermissionsLevel = permissionOperator }), "", false},
		{"lost long ago, editor", lostLongAgo(func(l *leveldat.Data) { l.EditorWorldType = editorProject }), "", false},
		{"lost long ago, experiment", lostLongAgo(func(l *leveldat.Data) { l.Experiments = map[string]any{"gametest": uint8(1)} }), "", false},
		{"lost long ago, packs", lostLongAgo(func(*leveldat.Data) {}), "[{}]", false},
	} {
		dir := t.TempDir()
		if c.packs != "" {
			if err := os.WriteFile(filepath.Join(dir, behaviorPacksFile), []byte(c.packs), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		s := &Server{log: slog.New(slog.DiscardHandler)}
		s.conf.Achievements = true
		l := &leveldat.Data{LastOpenedWithVersion: []int32{1, 26, 70, 3, 0}, Generator: 1}
		c.change(l)
		s.openAchievements(l, dir, false)
		if s.level.Achievements != c.want || l.HasBeenLoadedInCreative == c.want {
			t.Errorf("%s: gives %v, lost %v", c.name, s.level.Achievements, l.HasBeenLoadedInCreative)
		}
	}
}

// lostLongAgo makes a change that also makes the world one that lost its achievements before
// versions could give them back.
func lostLongAgo(change func(l *leveldat.Data)) func(l *leveldat.Data) {
	return func(l *leveldat.Data) {
		l.HasBeenLoadedInCreative, l.LastOpenedWithVersion = true, []int32{1, 26, 51, 1, 0}
		change(l)
	}
}
