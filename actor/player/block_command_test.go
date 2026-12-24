package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/command"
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
	waitRegion(t, d, func(*world.Region) bool { return p.entity.Region() != nil })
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

// TestCommandBlockNBT reads a saved command block and writes it back with BDS's keys,
// the misspelt LPCondionalMode included; LastOutput is dropped when TrackOutput is off.
func TestCommandBlockNBT(t *testing.T) {
	p := testPlayer(t)
	saved := map[string]any{
		"id": "CommandBlock", "Command": "say hi", "CustomName": "Bob", "LastOutput": "commands.say.success",
		"LastOutputParams": []any{"a", "b"}, "TrackOutput": uint8(1), "SuccessCount": int32(3),
		"TickDelay": int32(7), "ExecuteOnFirstTick": uint8(1), "LastExecution": int64(99),
		"powered": uint8(1), "auto": uint8(1), "conditionMet": uint8(1), "LPCommandMode": int32(1),
		"LPCondionalMode": uint8(1), "LPRedstoneMode": uint8(0), "isMovable": uint8(1), "Unknown": int32(5),
	}
	cb := p.s.loadCommandBlock(saved)
	if cb.Version != commandBlockVersion || cb.TickDelay != 7 || cb.SuccessCount != 3 || !cb.auto || !cb.powered || !cb.conditionMet {
		t.Fatalf("loaded wrong: %+v", cb)
	}
	out := cb.SaveData(cube.Pos{1, 2, 3})
	for k, want := range saved {
		if k == "LastOutputParams" {
			continue
		}
		if out[k] != want {
			t.Errorf("%s saved as %v, want %v", k, out[k], want)
		}
	}
	if out["Version"] != int32(39) || out["x"] != int32(1) {
		t.Errorf("version or position wrong: %v", out)
	}
	if ps, _ := out["LastOutputParams"].([]any); len(ps) != 2 || ps[1] != "b" {
		t.Errorf("params saved as %v", out["LastOutputParams"])
	}

	off := p.s.loadCommandBlock(map[string]any{"TrackOutput": uint8(0), "LastOutput": "x", "CommandJSON": "{}"})
	if off.LastOutput != "" || off.Version != commandBlockVersionJSON || off.TrackOutput {
		t.Errorf("track off / old version: %+v", off)
	}
	if fresh := p.s.loadCommandBlock(map[string]any{}); !fresh.TrackOutput || fresh.auto {
		t.Errorf("defaults: %+v", fresh)
	}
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
		if cb.Command != "say hi" || cb.CustomName != "Box" || cb.TickDelay != 4 || cb.auto {
			t.Errorf("update applied wrong: %+v", cb)
		}
		// Always Active schedules the first run after the delay.
		pk.NeedsRedstone = false
		handleCommandBlockUpdate(p, pk)
		if !cb.auto || !r.ScheduledTickAt(pos, b, 4) {
			t.Error("Always Active scheduled no run")
		}
	})
}

// TestCommandBlockPower checks the redstone edge: the rising edge schedules a run after the
// delay (none with ExecuteOnFirstTick), a chain block schedules nothing, power loss cancels.
func TestCommandBlockPower(t *testing.T) {
	t.Parallel()
	p, d := commandWorld(t)
	pos, chain := cube.Pos{2, -50, 4}, cube.Pos{4, -50, 4}
	onRegion(d, func(r *world.Region) {
		cb := placeCommand(t, p, r, pos, blockname.CommandBlock, cube.FaceEast, false)
		cb.TickDelay = 5
		b, _ := r.Block(pos, 0)
		p.s.PowerCommandBlock(r, pos, true)
		if !cb.powered || !r.ScheduledTickAt(pos, b, 5) {
			t.Fatal("rising edge scheduled no run after TickDelay")
		}
		p.s.PowerCommandBlock(r, pos, false)
		if cb.powered || r.HasScheduledTick(pos, b) {
			t.Fatal("power loss kept the run")
		}
		cb.ExecuteOnFirstTick = true
		p.s.PowerCommandBlock(r, pos, true)
		if !r.ScheduledTickAt(pos, b, 0) {
			t.Error("ExecuteOnFirstTick did not schedule for the next tick")
		}
		placeCommand(t, p, r, chain, blockname.ChainCommandBlock, cube.FaceEast, false)
		cbn, _ := r.Block(chain, 0)
		p.s.PowerCommandBlock(r, chain, true)
		if r.HasScheduledTick(chain, cbn) {
			t.Error("a chain block scheduled itself from power")
		}
	})
}

// TestCommandBlockChain runs an impulse block into a chain: Always Active chain blocks run in
// the same tick, one needing redstone is passed over, a conditional block follows the success
// of the block behind it, and a block runs at most once a tick.
func TestCommandBlockChain(t *testing.T) {
	t.Parallel()
	p, d := commandWorld(t)
	y := -50
	at := func(x int) cube.Pos { return cube.Pos{x, y, 8} }
	onRegion(d, func(r *world.Region) {
		head := placeCommand(t, p, r, at(1), blockname.CommandBlock, cube.FaceEast, false)
		a := placeCommand(t, p, r, at(2), blockname.ChainCommandBlock, cube.FaceEast, false)
		off := placeCommand(t, p, r, at(3), blockname.ChainCommandBlock, cube.FaceEast, false)
		cond := placeCommand(t, p, r, at(4), blockname.ChainCommandBlock, cube.FaceEast, true)
		head.Command, a.Command, off.Command, cond.Command = "searge", "searge", "searge", "searge"
		a.auto, cond.auto = true, true
		head.conditionMet = true
		b, _ := r.Block(at(1), 0)
		p.s.TickCommandBlock(r, at(1), b)
		if head.SuccessCount != 1 || a.SuccessCount != 1 || off.SuccessCount != 0 {
			t.Fatalf("chain ran wrong: head %d a %d off %d", head.SuccessCount, a.SuccessCount, off.SuccessCount)
		}
		// The block behind cond is off, which did not run: its success count is 0.
		if cond.conditionMet || cond.SuccessCount != 0 {
			t.Errorf("conditional block ran after a failure: %+v", cond)
		}
		off.SuccessCount = 2
		head.LastExecution, a.LastExecution = 0, 0
		// Same tick again: the head refuses, nothing past it runs.
		head.LastExecution = r.CurrentTick()
		p.s.TickCommandBlock(r, at(1), b)
		if cond.SuccessCount != 0 {
			t.Error("the chain ran from a head that already ran this tick")
		}
		head.LastExecution = r.CurrentTick() - 1
		p.s.TickCommandBlock(r, at(1), b)
		if !cond.conditionMet || cond.SuccessCount != 1 {
			t.Errorf("conditional block did not run after a success: %+v", cond)
		}
		// A delayed chain block stops the walk and schedules itself.
		a.TickDelay = 3
		head.LastExecution = r.CurrentTick() - 1
		cond.SuccessCount = 0
		p.s.TickCommandBlock(r, at(1), b)
		ab, _ := r.Block(at(2), 0)
		if !r.ScheduledTickAt(at(2), ab, 3) || cond.SuccessCount != 0 {
			t.Error("a delayed chain block did not stop the walk")
		}
		// The rule off: nothing runs and the success count goes to 0.
		p.s.ruleSet.Load().CommandBlocksEnabled = false
		head.LastExecution = r.CurrentTick() - 1
		p.s.TickCommandBlock(r, at(1), b)
		if head.SuccessCount != 0 {
			t.Error("a command block ran with commandblocksenabled off")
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
		cb.Command, cb.conditionMet = "searge", true
		b, _ := r.Block(pos, 0)
		p.s.TickCommandBlock(r, pos, b)
		if cb.LastOutput != "#itzlipofutz" || cb.SaveData(pos)["LastOutput"] != "#itzlipofutz" {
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
