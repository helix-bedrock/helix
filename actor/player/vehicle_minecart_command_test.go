package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// noteCommand is the name of the command that writes down who runs it.
const noteCommand = "note"

// ran is one run of the note command.
type ran struct {
	name  string
	at    mgl32.Vec3
	self  command.Target
	level command.Permission
}

// commandCart is a command block minecart on an unpowered activator rail, the runs of its note command, and
// a way to give the rail power.
func commandCart(t *testing.T) (p *Player, d *world.Dimension, m *Minecart, runs *[]ran, power func(on bool)) {
	t.Helper()
	p, d = commandWorld(t)
	runs = new([]ran)
	note, err := command.NewBuilder(noteCommand, "").Overload(func(src command.Source, _ command.Args, out *command.Output) {
		*runs = append(*runs, ran{name: src.Name(), at: src.Position(), self: NewContextSource(src).Executor(), level: src.Permission()})
		out.Success(messagekey.CommandsSummonSuccess)
	}).Build()
	if err != nil {
		t.Fatal(err)
	}
	p.s.commands = command.NewManager(nil)
	p.s.commands.Register("", note)
	pos := cube.Pos{4, -50, 4}
	power = func(on bool) {
		onRegion(d, func(r *world.Region) {
			setNamed(t, p, r, pos.Side(cube.FaceDown), blockname.Stone, nil)
			setNamed(t, p, r, pos, blockname.ActivatorRail, map[string]any{statename.RailDirection: int32(0), statename.RailDataBit: nbtnum.Bool(on)})
		})
	}
	power(false)
	m = p.s.SpawnMinecart(d, entityname.CommandBlockMinecart, blockCenter(pos))
	waitRegion(t, d, func(r *world.Region) bool { return m.entity.Region() == r })
	return p, d, m, runs, power
}

// noteEdit is the editor's update that gives the cart the note command under the name Bob.
func noteEdit(m *Minecart) *packet.CommandBlockUpdate {
	return &packet.CommandBlockUpdate{
		MinecartEntityRuntimeID: m.entity.RuntimeID(), Command: noteCommand, Name: "Bob", ShouldTrackOutput: true, TickDelay: 200, ExecuteOnFirstTick: true,
	}
}

// TestCommandCartRuns checks that the cart runs its command as itself, once, when its rail gets power, and
// not before.
func TestCommandCartRuns(t *testing.T) {
	t.Parallel()
	p, d, m, runs, power := commandCart(t)
	onRegion(d, func(*world.Region) { handleCommandBlockUpdate(p, noteEdit(m)) })
	waitTicks(t, d, 5)
	onRegion(d, func(*world.Region) {
		if len(*runs) != 0 {
			t.Error("ran on a rail without power")
		}
	})
	power(true)
	waitTicks(t, d, 5)
	onRegion(d, func(*world.Region) {
		if len(*runs) != 1 {
			t.Fatalf("ran %d times, want once", len(*runs))
		}
		got := (*runs)[0]
		if self, ok := got.self.(EntityTarget); !ok || self.e != m.entity || got.name != "Bob§r" || got.at != m.entity.Position() || got.level != command.Host {
			t.Errorf("ran as %+v", got)
		}
		if m.command.SuccessCount != 1 || m.command.LastOutput != messagekey.CommandsSummonSuccess {
			t.Errorf("kept %d successes and the output %q", m.command.SuccessCount, m.command.LastOutput)
		}
	})
}

// TestCommandCartEditRefused checks that a player without operator rights changes nothing.
func TestCommandCartEditRefused(t *testing.T) {
	t.Parallel()
	p, d, m, _, _ := commandCart(t)
	onRegion(d, func(*world.Region) {
		p.abilities = DefaultAbilities()
		handleCommandBlockUpdate(p, noteEdit(m))
		if m.command.Command != "" {
			t.Error("the command was changed")
		}
	})
}

// TestCommandCartSyntax checks that the editor is told at once of a command that does not read.
func TestCommandCartSyntax(t *testing.T) {
	t.Parallel()
	p, d, m, _, _ := commandCart(t)
	onRegion(d, func(*world.Region) {
		pk := noteEdit(m)
		pk.Command = "bogus"
		handleCommandBlockUpdate(p, pk)
		if m.command.LastOutput != messagekey.CommandsGenericSyntax {
			t.Errorf("last output is %q", m.command.LastOutput)
		}
	})
}

// TestCommandCartSaves checks that a saved cart comes back with its command and name, and says what BDS
// needs to go on with it.
func TestCommandCartSaves(t *testing.T) {
	t.Parallel()
	p, d, m, _, power := commandCart(t)
	onRegion(d, func(*world.Region) { handleCommandBlockUpdate(p, noteEdit(m)) })
	power(true)
	waitTicks(t, d, 3)
	onRegion(d, func(r *world.Region) {
		saved, ok := m.saveEntity(m.entity)
		if !ok {
			t.Fatal("not saved")
		}
		groups, _ := saved.Data[KeyDefinitions].([]any)
		if saved.Data[nbtkey.Identifier] != entityname.CommandBlockMinecart || saved.Data[mobKeyCustomNameVisible] != uint8(1) || len(groups) != 3 {
			t.Errorf("saved %v", saved.Data)
		}
		saved.ID++
		if !p.s.loadCart(r, mcdb.ChunkPos{}, saved, entityname.CommandBlockMinecart) {
			t.Fatal("not loaded")
		}
		for _, e := range r.AppendEntities(nil) {
			if back, isCart := e.Owner().(*Minecart); isCart && back != m && (back.command.Command != noteCommand || back.command.CustomName != "Bob" || !back.command.Ticking()) {
				t.Errorf("came back as %+v", back.command)
			}
		}
	})
}

// TestCommandCartDrops checks that a broken cart leaves a plain minecart with the cart's name.
func TestCommandCartDrops(t *testing.T) {
	t.Parallel()
	p, d, m, _, _ := commandCart(t)
	onRegion(d, func(*world.Region) {
		handleCommandBlockUpdate(p, noteEdit(m))
		if got := m.dropped(); got.Name != entityname.Minecart || got.CustomName() != "Bob" {
			t.Errorf("leaves %+v", got)
		}
	})
}
