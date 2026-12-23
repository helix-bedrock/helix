package vanilla_test

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/command/vanilla"
	"github.com/helix-bedrock/protocol"
)

// ownerSource may run everything.
type ownerSource struct{}

func (ownerSource) Name() string                              { return "Owner" }
func (ownerSource) Permission() command.Permission            { return command.Owner }
func (ownerSource) Position() mgl32.Vec3                      { return mgl32.Vec3{} }
func (ownerSource) Rotation() (yaw, pitch float32)            { return 0, 0 }
func (ownerSource) Targets(command.Selector) []command.Target { return nil }

// /time offers its words, which day a marker is taken from and what can be asked.
func TestTimeOffers(t *testing.T) {
	s, err := player.NewSetup(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := vanilla.Register(s); err != nil {
		t.Fatal(err)
	}
	pk := player.Commands(s).Packet(ownerSource{})
	var offers []string
	for _, c := range pk.Commands {
		if c.Name != "time" {
			continue
		}
		for _, o := range c.Overloads {
			for _, p := range o.Parameters {
				if p.Type&protocol.CommandArgEnum == 0 {
					continue
				}
				for _, i := range pk.Enums[p.Type&0xffff].ValueIndices {
					offers = append(offers, pk.EnumValues[i])
				}
			}
		}
	}
	want := []string{
		"add", "set", "set", "next", "previous", "stay", "query", "time", "daytime", "gametime", "day", "pause", "resume",
		"of", "add", "of", "set", "of", "set", "next", "previous", "stay", "of", "query", "time", "of", "pause", "of", "resume",
	}
	if !slices.Equal(offers, want) {
		t.Errorf("/time offers %v, want %v", offers, want)
	}
}
