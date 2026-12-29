// Package commandblock_test tests when command blocks run and what they keep.
package commandblock_test

import (
	"math"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/commandblock"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// What BDS writes as Version: version now, versionJSON for a block of the CommandJSON days.
const (
	version     = int32(57)
	versionJSON = int32(2)
)

// testWorld is a flat world with command blocks and nothing else that acts. It is their Runner too.
type testWorld struct {
	blocks *registry.Blocks
	table  *commandblock.Table
	d      *world.Dimension
	rules  *gamerule.Rules
	// ran is every command run, with the name it ran as; answer is what each of them says.
	ran    []string
	answer command.Output
}

// Load brings back no block entity: the tests place theirs.
func (*testWorld) Load(cube.Pos, map[string]any) (world.BlockEntity, bool) { return nil, false }

// New makes the block entity of a command block.
func (w *testWorld) New(block uint32) world.BlockEntity {
	if _, ok := w.table.Mode(block); !ok {
		return nil
	}
	return w.table.New()
}

// Rules are the world's game rules.
func (w *testWorld) Rules() *gamerule.Rules { return w.rules }

// RunCommand notes the command and gives w.answer.
func (w *testWorld) RunCommand(_ *world.Region, _ cube.Pos, name, text string) (successes uint32, first command.Message) {
	w.ran = append(w.ran, name+": "+text)
	if m := w.answer.Messages(); len(m) > 0 {
		first = m[0]
	}
	return w.answer.Successes(), first
}

// openWorld opens the world with chunk 0,0 loaded and BDS's default rules for command blocks.
func openWorld(t *testing.T) *testWorld {
	t.Helper()
	reg := regtest.Vanilla(t)
	w := &testWorld{
		blocks: reg.Blocks, table: commandblock.NewTable(reg.Blocks), d: regiontest.OpenFlat(t, reg, nil),
		rules: &gamerule.Rules{CommandBlocksEnabled: true, CommandBlockOutput: true, MaxCommandChainLength: math.MaxUint16},
	}
	w.d.SetBlockEntities(w)
	v := w.d.AddViewer(func(packet.Packet) {}, func() {})
	t.Cleanup(v.Close)
	v.Move(mcdb.ChunkPos{}, 2)
	regiontest.WaitZone(t, v)
	return w
}

// run runs fn on the region owning chunk 0,0 and waits for it.
func (w *testWorld) run(fn func(r *world.Region)) { regiontest.Run(w.d, mcdb.ChunkPos{}, fn) }

// place sets a command block of name facing face, conditional or not, and returns its block entity.
func (w *testWorld) place(t *testing.T, r *world.Region, pos cube.Pos, name string, face cube.Face, conditional bool) *commandblock.Block {
	t.Helper()
	regiontest.SetNamed(t, w.blocks, r, pos, name, map[string]any{statename.FacingDirection: int32(face), statename.ConditionalBit: nbtnum.Bool(conditional)})
	cb, ok := commandblock.At(r, pos)
	if !ok {
		t.Fatalf("no command block entity at %v", pos)
	}
	return cb
}

// private is the private state of cb.
func private(cb *commandblock.Block) *commandblock.Private {
	return commandblock.Inside(inside.Open(), cb)
}

// TestSaved reads a saved command block and writes it back with BDS's keys,
// the misspelt LPCondionalMode included; LastOutput is dropped when TrackOutput is off.
func TestSaved(t *testing.T) {
	t.Parallel()
	table := commandblock.NewTable(regtest.Vanilla(t).Blocks)
	saved := map[string]any{
		"id": commandblock.EntityID, "Command": "say hi", "CustomName": "Bob", "LastOutput": "commands.say.success",
		"LastOutputParams": []any{"a", "b"}, "TrackOutput": uint8(1), "SuccessCount": int32(3),
		"TickDelay": int32(7), "ExecuteOnFirstTick": uint8(1), "LastExecution": int64(99),
		"powered": uint8(1), "auto": uint8(1), "conditionMet": uint8(1), "LPCommandMode": int32(1),
		"LPCondionalMode": uint8(1), "LPRedstoneMode": uint8(0), "isMovable": uint8(1), "Unknown": int32(5),
	}
	cb := table.Load(saved)
	if in := private(cb); cb.Version != version || cb.TickDelay != 7 || cb.SuccessCount != 3 || !*in.Auto || !*in.Powered || !*in.ConditionMet {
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
	if out["Version"] != version || out["x"] != int32(1) {
		t.Errorf("version or position wrong: %v", out)
	}
	if ps, _ := out["LastOutputParams"].([]any); len(ps) != 2 || ps[1] != "b" {
		t.Errorf("params saved as %v", out["LastOutputParams"])
	}

	off := table.Load(map[string]any{"TrackOutput": uint8(0), "LastOutput": "x", "CommandJSON": "{}"})
	if off.LastOutput != "" || off.Version != versionJSON || off.TrackOutput {
		t.Errorf("track off / old version: %+v", off)
	}
	if fresh := table.Load(map[string]any{}); !fresh.TrackOutput || *private(fresh).Auto {
		t.Errorf("defaults: %+v", fresh)
	}
}

// TestPower checks the redstone edge: the rising edge schedules a run after the
// delay (none with ExecuteOnFirstTick), a chain block schedules nothing, power loss cancels.
func TestPower(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	pos, chain := cube.Pos{2, -50, 4}, cube.Pos{4, -50, 4}
	w.run(func(r *world.Region) {
		cb := w.place(t, r, pos, blockname.CommandBlock, cube.FaceEast, false)
		cb.TickDelay = 5
		b, _ := r.Block(pos, 0)
		w.table.Power(r, pos, true)
		if !*private(cb).Powered || !r.ScheduledTickAt(pos, b, 5) {
			t.Fatal("rising edge scheduled no run after TickDelay")
		}
		w.table.Power(r, pos, false)
		if *private(cb).Powered || r.HasScheduledTick(pos, b) {
			t.Fatal("power loss kept the run")
		}
		cb.ExecuteOnFirstTick = true
		w.table.Power(r, pos, true)
		if !r.ScheduledTickAt(pos, b, 0) {
			t.Error("ExecuteOnFirstTick did not schedule for the next tick")
		}
		w.place(t, r, chain, blockname.ChainCommandBlock, cube.FaceEast, false)
		cbn, _ := r.Block(chain, 0)
		w.table.Power(r, chain, true)
		if r.HasScheduledTick(chain, cbn) {
			t.Error("a chain block scheduled itself from power")
		}
	})
}

// TestChain runs an impulse block into a chain: Always Active chain blocks run in
// the same tick, one needing redstone is passed over, a conditional block follows the success
// of the block behind it, and a block runs at most once a tick.
func TestChain(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := -50
	at := func(x int) cube.Pos { return cube.Pos{x, y, 8} }
	w.run(func(r *world.Region) {
		head := w.place(t, r, at(1), blockname.CommandBlock, cube.FaceEast, false)
		a := w.place(t, r, at(2), blockname.ChainCommandBlock, cube.FaceEast, false)
		off := w.place(t, r, at(3), blockname.ChainCommandBlock, cube.FaceEast, false)
		cond := w.place(t, r, at(4), blockname.ChainCommandBlock, cube.FaceEast, true)
		head.Command, a.Command, off.Command, cond.Command = "searge", "searge", "searge", "searge"
		*private(a).Auto, *private(cond).Auto = true, true
		*private(head).ConditionMet = true
		b, _ := r.Block(at(1), 0)
		w.table.Tick(r, at(1), b, w)
		if head.SuccessCount != 1 || a.SuccessCount != 1 || off.SuccessCount != 0 {
			t.Fatalf("chain ran wrong: head %d a %d off %d", head.SuccessCount, a.SuccessCount, off.SuccessCount)
		}
		// The block behind cond is off, which did not run: its success count is 0.
		if *private(cond).ConditionMet || cond.SuccessCount != 0 {
			t.Errorf("conditional block ran after a failure: %+v", cond)
		}
		off.SuccessCount = 2
		head.LastExecution, a.LastExecution = 0, 0
		// Same tick again: the head refuses, nothing past it runs.
		head.LastExecution = r.CurrentTick()
		w.table.Tick(r, at(1), b, w)
		if cond.SuccessCount != 0 {
			t.Error("the chain ran from a head that already ran this tick")
		}
		head.LastExecution = r.CurrentTick() - 1
		w.table.Tick(r, at(1), b, w)
		if !*private(cond).ConditionMet || cond.SuccessCount != 1 {
			t.Errorf("conditional block did not run after a success: %+v", cond)
		}
		// A delayed chain block stops the walk and schedules itself.
		a.TickDelay = 3
		head.LastExecution = r.CurrentTick() - 1
		cond.SuccessCount = 0
		w.table.Tick(r, at(1), b, w)
		ab, _ := r.Block(at(2), 0)
		if !r.ScheduledTickAt(at(2), ab, 3) || cond.SuccessCount != 0 {
			t.Error("a delayed chain block did not stop the walk")
		}
		// The rule off: nothing runs and the success count goes to 0.
		w.rules.CommandBlocksEnabled = false
		head.LastExecution = r.CurrentTick() - 1
		w.table.Tick(r, at(1), b, w)
		if head.SuccessCount != 0 {
			t.Error("a command block ran with commandblocksenabled off")
		}
	})
}

// TestCommandRuns runs a command that succeeds twice: the block keeps the count and the first line, and
// the command runs under the block's name, "!" without one.
func TestCommandRuns(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	w.answer.Success("commands.a", "x")
	w.answer.Success("commands.b")
	pos := cube.Pos{2, -50, 2}
	w.run(func(r *world.Region) {
		cb := w.place(t, r, pos, blockname.CommandBlock, cube.FaceEast, false)
		b, _ := r.Block(pos, 0)
		for _, name := range []string{"", "Box"} {
			cb.Command, cb.CustomName, cb.LastExecution = " say hi ", name, r.CurrentTick()-1
			*private(cb).ConditionMet = true
			w.table.Tick(r, pos, b, w)
		}
		if len(w.ran) != 2 || w.ran[0] != "!§r: say hi" || w.ran[1] != "Box§r: say hi" {
			t.Errorf("ran %q", w.ran)
		}
		if cb.SuccessCount != 2 || cb.ComparatorSignal(r, pos) != 2 || cb.LastOutput != "commands.a" || len(cb.LastOutputParams) != 1 {
			t.Errorf("kept %d successes, output %q %q", cb.SuccessCount, cb.LastOutput, cb.LastOutputParams)
		}
	})
}
