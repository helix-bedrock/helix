package vanilla_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/internal/servertest"
)

// locateSeed is the seed of the BDS 1.26.70 world the answers below were read from.
const locateSeed int64 = 236621124415672384

// TestLocate runs /locate from the console (at the world's origin) on a vanilla world and
// checks the answers against the ones BDS 1.26.70 gave from the same spot.
func TestLocate(t *testing.T) {
	conf := servertest.Config(t)
	seed := locateSeed
	conf.WorldType, conf.Seed = "vanilla", &seed
	s, stop := servertest.Run(t, conf)
	defer stop()
	for _, c := range []struct {
		line string
		want command.Message
	}{
		{"locate structure village", command.Message{Success: true, Translate: true, Text: "commands.locate.structure.success",
			Params: []string{"minecraft:village", "-216", "88", "233"}}},
		{"locate structure minecraft:trial_chambers", command.Message{Success: true, Translate: true, Text: "commands.locate.structure.success",
			Params: []string{"minecraft:trial_chambers", "311", "119", "332"}}},
		{"locate structure fortress", command.Message{Translate: true, Text: "commands.locate.structure.fail.nostructurefound"}},
		{"locate structure nosuch", command.Message{Translate: true, Text: "commands.locate.structure.fail.nostructurefound"}},
		{"locate biome minecraft:plains", command.Message{Success: true, Translate: true, Text: "commands.locate.biome.success",
			Params: []string{"minecraft:plains", "-32", "63", "-32", "45"}}},
	} {
		out := s.RunCommand(c.line)
		if out == nil {
			t.Fatalf("%s: no output", c.line)
		}
		msgs := out.Messages()
		if len(msgs) != 1 || msgs[0].Success != c.want.Success || msgs[0].Text != c.want.Text || !slices.Equal(msgs[0].Params, c.want.Params) {
			t.Errorf("%s: got %+v, want %+v", c.line, msgs, c.want)
		}
	}
}
