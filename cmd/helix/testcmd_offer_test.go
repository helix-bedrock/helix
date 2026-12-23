package main

import (
	"sync/atomic"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/protocol"
)

type ownerSource struct{}

func (ownerSource) Name() string                              { return "Owner" }
func (ownerSource) Permission() command.Permission            { return command.Owner }
func (ownerSource) Position() mgl32.Vec3                      { return mgl32.Vec3{} }
func (ownerSource) Rotation() (yaw, pitch float32)            { return 0, 0 }
func (ownerSource) Targets(command.Selector) []command.Target { return nil }

// Every test command is declared, and none hides its words in free text, which the client
// could not suggest.
func TestTestCommandsOffer(t *testing.T) {
	s, err := player.NewSetup(nil)
	if err != nil {
		t.Fatal(err)
	}
	var srv atomic.Pointer[helix.Server]
	var mode, names atomic.Int32
	err = registerToolCommands(s, &srv)
	if err != nil {
		t.Fatal(err)
	}
	err = registerTestCommands(s, &srv, func(*player.Player) *itemTestDrops { return nil }, &mode, &names, &chestTestFlags{})
	if err != nil {
		t.Fatal(err)
	}
	pk := player.Commands(s).Packet(ownerSource{})
	if len(pk.Commands) < 20 {
		t.Fatalf("only %d commands", len(pk.Commands))
	}
	for _, c := range pk.Commands {
		for _, o := range c.Overloads {
			for _, p := range o.Parameters {
				if p.Type == protocol.CommandArgValid|protocol.CommandArgTypeMessageRoot {
					t.Errorf("/%s takes %q as free text", c.Name, p.Name)
				}
			}
		}
	}
}
