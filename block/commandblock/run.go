package commandblock

import (
	"math"
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// seargeLines is how many seargeSays.searge lines the "help" easter egg picks from.
const seargeLines = 12

// The easter eggs of a command block, by the command written in it.
const (
	// seargeWord gives seargeAnswer.
	seargeWord   = "searge"
	seargeAnswer = "#itzlipofutz"
	// seargeHelp gives one of the lines clients have by the key seargeLine and a number from 1.
	seargeHelp = "help"
	seargeLine = "seargeSays.searge"
)

// Runner carries out what command blocks run.
type Runner interface {
	// Rules are the game rules now: they may change between two runs of one chain.
	Rules() *gamerule.Rules
	// RunCommand runs the command text as the block at pos, called name. It returns how often it
	// succeeded and the first line it said, the zero Message for none, and shows operators what BDS
	// shows them. Runs: owner of the region.
	RunCommand(r *world.Region, pos cube.Pos, name, text string) (successes uint32, first command.Message)
}

// Edit is what a player asks for in the editor of a command block.
type Edit struct {
	// Mode is the mode the block gets, Conditional its conditional bit.
	Mode        Mode
	Conditional bool
	// NeedsRedstone is off for Always Active.
	NeedsRedstone bool
	// Command is the command text, Name the name it runs as, "" for none.
	Command, Name string
	// TrackOutput keeps the last output.
	TrackOutput bool
	// TickDelay and ExecuteOnFirstTick are the fields of Block of the same name.
	TickDelay          int32
	ExecuteOnFirstTick bool
}

// Edit changes the command block at pos as the editor asks, in BDS's order: the command is trimmed and a
// new text resets the version, the success count goes to 0, then output tracking, delay and first-tick,
// then the block becomes the mode's (facing kept, conditional_bit set), then needs-redstone (Always
// Active now schedules a run), then the name; what changed is sent. Turning output tracking off clears
// the last output: the editor's clear button sends off and then on. It does nothing where there is no
// command block. Runs: owner of the region.
func (t *Table) Edit(r *world.Region, pos cube.Pos, e Edit) {
	cb, ok := At(r, pos)
	if !ok {
		return
	}
	block, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	oldMode, _ := t.Mode(block)
	cb.dirty = true
	if text := strings.TrimSpace(e.Command); text != cb.Command {
		cb.Command, cb.Version = text, version
	}
	cb.SuccessCount = 0
	cb.TrackOutput = e.TrackOutput
	if !cb.TrackOutput {
		cb.clearOutput()
	}
	cb.TickDelay = e.TickDelay
	cb.ExecuteOnFirstTick = e.ExecuteOnFirstTick
	if next, ok := t.State(block, e.Mode, e.Conditional); ok && next != block {
		r.SetBlock(pos, 0, next)
		block = next
	}
	needed := !cb.auto
	cb.auto = !e.NeedsRedstone
	if (needed || (e.Mode != oldMode && e.Mode == Repeating)) && cb.auto {
		t.activate(r, pos, block, cb)
	}
	cb.CustomName = e.Name
	cb.Changed(r, pos)
}

// activate is BDS's Always Active step: an impulse or repeating block that is not
// powered refreshes its condition and schedules its run.
func (t *Table) activate(r *world.Region, pos cube.Pos, block uint32, cb *Block) {
	mode, ok := t.Mode(block)
	if !ok || cb.powered || mode == Chain {
		return
	}
	t.met(r, pos, block, cb)
	r.ScheduleTick(pos, block, cb.delay(), 0)
}

// Power is redstone reaching (on) or leaving a command block, as BDS: the powered
// flag follows; losing power cancels the pending run of a block that needs redstone; the
// rising edge of an impulse or repeating block that needs redstone refreshes its condition
// and schedules its run (on the next tick with ExecuteOnFirstTick, else after TickDelay).
// A chain block only records power. Runs: owner of the region.
func (t *Table) Power(r *world.Region, pos cube.Pos, on bool) {
	cb, ok := At(r, pos)
	if !ok {
		return
	}
	block, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	mode, ok := t.Mode(block)
	if !ok {
		return
	}
	was := cb.powered
	if was != on {
		cb.powered, cb.dirty = on, true
	}
	switch {
	case !on && !cb.auto:
		r.CancelTick(pos, block)
	case on && !was && !cb.auto && mode != Chain:
		t.met(r, pos, block, cb)
		r.ScheduleTick(pos, block, cb.delay(), 0)
	}
	cb.flush(r, pos)
}

// Tick is a command block's scheduled tick, as BDS: an impulse block runs if its
// cached condition holds and then walks its chain; a repeating block does the same with the
// condition refreshed after it is read (so a conditional repeater follows one run late) and
// schedules its next run after TickDelay while powered or Always Active; a chain block takes
// one chain step and walks on. Runs: owner of the region.
func (t *Table) Tick(r *world.Region, pos cube.Pos, block uint32, by Runner) {
	cb, ok := At(r, pos)
	if !ok {
		return
	}
	mode, ok := t.Mode(block)
	if !ok {
		return
	}
	if mode == Chain {
		if (cb.powered || cb.auto) && t.step(r, pos, block, cb, true, by) {
			t.walk(r, pos, block, by)
		}
		return
	}
	met := cb.conditionMet
	if mode == Repeating {
		t.met(r, pos, block, cb)
	}
	switch {
	case met:
		ran := true
		if cb.Command == "" {
			cb.setSuccess(0)
		} else {
			ran = t.run(r, pos, block, cb, by)
		}
		cb.flush(r, pos)
		if ran {
			t.walk(r, pos, block, by)
		}
	case t.Conditional(block):
		cb.setSuccess(0)
	}
	cb.flush(r, pos)
	if mode != Repeating || (!cb.powered && !cb.auto) {
		return
	}
	// The command may have changed the block: only a repeating block still there goes on.
	if now, ok := r.Block(pos, 0); ok {
		if m, ok := t.Mode(now); ok && m == Repeating {
			r.ScheduleTick(pos, now, cb.TickDelay, 0)
		}
	}
}

// walk is BDS's chain walk from the block at pos: each step goes to the block it points
// at, which must be a chain command block, for at most maxCommandChainLength steps. A chain
// block that is neither powered nor Always Active is passed over; the walk stops where a step
// says so.
func (t *Table) walk(r *world.Region, pos cube.Pos, block uint32, by Runner) {
	for budget := by.Rules().MaxCommandChainLength; budget > 0; budget-- {
		pos = pos.Side(t.Facing(block))
		next, ok := r.Block(pos, 0)
		if !ok {
			return
		}
		if mode, ok := t.Mode(next); !ok || mode != Chain {
			return
		}
		cb, ok := At(r, pos)
		if !ok {
			return
		}
		if (cb.powered || cb.auto) && !t.step(r, pos, next, cb, false, by) {
			return
		}
		block = next
	}
}

// step is one chain block's turn, as BDS: one with a TickDelay reached by a walk
// schedules its own tick and stops the walk (it walks on from that tick); else its condition
// is refreshed and, if met, it runs, a run refused (rule off, already ran this tick) stopping
// the walk; a conditional block whose condition fails gets success count 0. It reports
// whether the walk goes on.
func (t *Table) step(r *world.Region, pos cube.Pos, block uint32, cb *Block, ownTick bool, by Runner) bool {
	if !ownTick && cb.TickDelay > 0 {
		r.ScheduleTick(pos, block, cb.TickDelay, 0)
		return false
	}
	goOn := true
	switch {
	case t.met(r, pos, block, cb):
		goOn = t.run(r, pos, block, cb, by)
	case t.Conditional(block):
		cb.setSuccess(0)
	}
	cb.flush(r, pos)
	return goOn
}

// run runs the block's command as BDS: refused (false, the chain stops) when the
// commandblocksenabled rule is off (success count 0) or the block already ran this tick. An
// empty command counts as a run with success count 0. "searge" and "help" are BDS's easter
// eggs. Otherwise the command runs as the block's source, its success count is kept, its first
// output line becomes LastOutput while TrackOutput is on.
func (t *Table) run(r *world.Region, pos cube.Pos, block uint32, cb *Block, by Runner) bool {
	if !by.Rules().CommandBlocksEnabled {
		cb.setSuccess(0)
		return false
	}
	now := r.CurrentTick()
	if cb.LastExecution == now {
		return false
	}
	cb.LastExecution = now
	mode, _ := t.Mode(block)
	conditional := t.Conditional(block)
	text := strings.TrimSpace(cb.Command)
	if text == "" {
		cb.setSuccess(0)
		return true
	}
	switch strings.ToLower(text) {
	case seargeWord:
		cb.setSuccess(1)
		cb.setOutput(seargeAnswer, nil, mode, conditional)
		return true
	case seargeHelp:
		cb.setSuccess(1)
		cb.setOutput(seargeLine+strconv.Itoa(1+rand.IntN(seargeLines)), nil, mode, conditional) //nolint:gosec // an easter egg, not security
		return true
	}
	successes, first := by.RunCommand(r, pos, cb.runName(), text)
	cb.setSuccess(int32(min(successes, math.MaxInt32))) //nolint:gosec // held to int32
	cb.setOutput(first.Text, first.Params, mode, conditional)
	return true
}
