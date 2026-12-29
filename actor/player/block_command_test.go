package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// commandWorld is a test world whose player passes the operator block check, with BDS's
// default command block rules.
func commandWorld(t *testing.T) (*Player, *world.Dimension) {
	t.Helper()
	p, d := machineWorld(t)
	p.abilities.SetGameMode(GameModeCreative, GameModeCreative)
	p.abilities.SetPermission(PermissionOperator)
	p.s.ruleSet.Load().CommandBlocksEnabled, p.s.ruleSet.Load().CommandBlockOutput, p.s.ruleSet.Load().MaxCommandChainLength = true, true, 65535
	waitPlayer(t, d, p)
	return p, d
}

// placeCommand sets a command block of name facing face, conditional or not, and returns its
// block entity.
func placeCommand(t *testing.T, p *Player, r *world.Region, pos cube.Pos, name string, face cube.Face, conditional bool) *CommandBlock {
	t.Helper()
	setNamed(t, p, r, pos, name, map[string]any{statename.FacingDirection: int32(face), statename.ConditionalBit: nbtnum.Bool(conditional)})
	cb, ok := CommandBlockAt(r, pos)
	if !ok {
		t.Fatalf("no command block entity at %v", pos)
	}
	return cb
}

// summonWorld is a commandWorld with mobs, whose player is out of the way of what is summoned.
func summonWorld(t *testing.T) (*Player, *world.Dimension) {
	t.Helper()
	p, d := commandWorld(t)
	p.s.setUpMobs()
	p.s.global = newGlobal(func(v any, _ []byte) { t.Errorf("global owner panicked: %v", v) })
	t.Cleanup(p.s.global.close)
	return p, d
}

// TestCommandBlockUpdate checks the editor's update: ignored from a player who fails the
// operator block check, else applied, the mode swapping the block with its facing kept and
// the conditional bit set.
func TestCommandBlockUpdate(t *testing.T) {
	t.Parallel()
	p, d := commandWorld(t)
	pos := cube.Pos{2, -50, 2}
	blocks := p.s.reg.Blocks
	onRegion(d, func(r *world.Region) {
		cb := placeCommand(t, p, r, pos, blockname.CommandBlock, cube.FaceEast, false)
		in := InsideCommandBlock(inside.Open(), cb)
		pk := &packet.CommandBlockUpdate{
			Block: true, Position: blockPos(pos), Mode: packet.CommandBlockRepeating, Conditional: true, NeedsRedstone: true,
			Command: "  say hi  ", Name: "Box", ShouldTrackOutput: true, TickDelay: 4,
		}
		op := p.abilities
		p.abilities = DefaultAbilities()
		handleCommandBlockUpdate(p, pk)
		p.abilities = op
		if cb.Command != "" {
			t.Fatal("a player without operator rights changed the block")
		}
		handleCommandBlockUpdate(p, pk)
		b, _ := r.Block(pos, 0)
		states := blocks.States(b)
		if blocks.Name(b) != blockname.RepeatingCommandBlock || states[statename.FacingDirection] != int32(cube.FaceEast) || states[statename.ConditionalBit] != uint8(1) {
			t.Fatalf("block is %s %v", blocks.Name(b), states)
		}
		now, ok := CommandBlockAt(r, pos)
		if !ok || now != cb {
			t.Fatal("the block entity was not kept across the mode change")
		}
		if cb.Command != "say hi" || cb.CustomName != "Box" || cb.TickDelay != 4 || *in.Auto {
			t.Errorf("update applied wrong: %+v", cb)
		}
		// Always Active schedules the first run after the delay.
		pk.NeedsRedstone = false
		handleCommandBlockUpdate(p, pk)
		if !*in.Auto || !r.ScheduledTickAt(pos, b, 4) {
			t.Error("Always Active scheduled no run")
		}
	})
}

// TestCommandBlockOutput stores the last output while TrackOutput is on and clears it when the
// editor turns tracking off, as its clear button does.
func TestCommandBlockOutput(t *testing.T) {
	t.Parallel()
	p, d := commandWorld(t)
	pos := cube.Pos{2, -50, 12}
	onRegion(d, func(r *world.Region) {
		cb := placeCommand(t, p, r, pos, blockname.CommandBlock, cube.FaceEast, false)
		cb.Command, *InsideCommandBlock(inside.Open(), cb).ConditionMet = "searge", true
		b, _ := r.Block(pos, 0)
		p.s.TickCommandBlock(r, pos, b)
		if cb.LastOutput != "#itzlipofutzli" || cb.SaveData(pos)["LastOutput"] != "#itzlipofutzli" {
			t.Fatalf("output not kept: %q", cb.LastOutput)
		}
		pk := &packet.CommandBlockUpdate{Block: true, Position: blockPos(pos), Command: "searge", NeedsRedstone: true}
		handleCommandBlockUpdate(p, pk)
		if cb.LastOutput != "" || cb.TrackOutput {
			t.Fatalf("tracking off kept the output %q", cb.LastOutput)
		}
		pk.ShouldTrackOutput = true
		handleCommandBlockUpdate(p, pk)
		if cb.LastOutput != "" || !cb.TrackOutput {
			t.Fatal("tracking back on brought the output back")
		}
		cb.TrackOutput = false
		cb.LastExecution = r.CurrentTick() - 1
		p.s.TickCommandBlock(r, pos, b)
		if cb.LastOutput != "" {
			t.Error("output kept with tracking off")
		}
	})
}

// TestCommandBlockFindsEntities resolves @e for a command block: it finds the entities of the
// block's region, not only players.
func TestCommandBlockFindsEntities(t *testing.T) {
	t.Parallel()
	p, d := commandWorld(t)
	p.s.setUpMobs()
	p.s.global = newGlobal(func(v any, _ []byte) { t.Errorf("global owner panicked: %v", v) })
	t.Cleanup(p.s.global.close)
	if _, ok := p.s.SpawnMob(d, entityname.Cow, mgl32.Vec3{3.5, -50, 8.5}, 0); !ok {
		t.Fatal("no cow")
	}
	onRegion(d, func(r *world.Region) {
		src := &CommandBlockSource{h: p.s, r: r, d: d, pos: cube.Pos{1, -50, 8}}
		cows := 0
		for _, target := range src.Targets(command.Selector{Kind: "e"}) {
			if e, ok := target.(EntityTarget); ok && e.entityType() == entityname.Cow {
				cows++
			}
		}
		if cows != 1 {
			t.Errorf("@e from a command block found %d cows, want 1", cows)
		}
	})
}
