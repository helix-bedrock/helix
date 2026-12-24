package player

import (
	"maps"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Command block modes, BDS's numbering, used in the CommandBlockUpdate packet too.
const (
	// CommandModeImpulse runs once on each rising redstone edge, or once when made Always Active.
	CommandModeImpulse int32 = iota
	// CommandModeRepeating runs every TickDelay ticks while powered or Always Active.
	CommandModeRepeating
	// CommandModeChain runs when the command block pointing into it runs.
	CommandModeChain
)

// commandModeBlocks are the block names by command block mode.
var commandModeBlocks = [...]string{blockname.CommandBlock, blockname.RepeatingCommandBlock, blockname.ChainCommandBlock}

// ContainerCommandBlockEditor is a command block's editor screen, with no slots.
const ContainerCommandBlockEditor = ContainerStructureEditor + 1

// BDS's NBT keys of a command block entity. The conditional mode key is spelt without the
// "t" in BDS's load and save both, and kept so.
const (
	cbKeyCommand            = "Command"
	cbKeyCustomName         = "CustomName"
	cbKeyLastOutput         = "LastOutput"
	cbKeyLastOutputParams   = "LastOutputParams"
	cbKeyTrackOutput        = "TrackOutput"
	cbKeySuccessCount       = "SuccessCount"
	cbKeyTickDelay          = "TickDelay"
	cbKeyExecuteOnFirstTick = "ExecuteOnFirstTick"
	cbKeyVersion            = "Version"
	cbKeyLastExecution      = "LastExecution"
	cbKeyPowered            = "powered"
	cbKeyAuto               = "auto"
	cbKeyConditionMet       = "conditionMet"
	cbKeyLPCommandMode      = "LPCommandMode"
	cbKeyLPConditionalMode  = "LPCondionalMode"
	cbKeyLPRedstoneMode     = "LPRedstoneMode"
	// cbKeyCommandJSON is the key of very old command blocks; only its presence is read.
	cbKeyCommandJSON = "CommandJSON"
)

// blockEntityCommandBlock is the command block entity's id.
const blockEntityCommandBlock = "CommandBlock"

// commandBlockKeys are the keys the block entity reads and writes itself.
var commandBlockKeys = [...]string{
	cbKeyCommand, cbKeyCustomName, cbKeyLastOutput, cbKeyLastOutputParams, cbKeyTrackOutput,
	cbKeySuccessCount, cbKeyTickDelay, cbKeyExecuteOnFirstTick, cbKeyVersion, cbKeyLastExecution,
	cbKeyPowered, cbKeyAuto, cbKeyConditionMet, cbKeyLPCommandMode, cbKeyLPConditionalMode,
	cbKeyLPRedstoneMode,
}

// Command block versions, as BDS stores them in Version.
const (
	// commandBlockVersion is the version BDS sets whenever the command text changes, and the
	// one of a saved block without the key.
	commandBlockVersion int32 = 39
	// commandBlockVersionJSON is the version of a saved block from the CommandJSON days.
	commandBlockVersionJSON int32 = 2
)

// maxLastOutput is how many bytes of LastOutput BDS saves.
const maxLastOutput = 32767

// commandBlockName is the name a command block without a custom name runs as: BDS's
// localised short name, "!" in every language file.
const commandBlockName = "!"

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

// CommandBlock is an impulse, repeating or chain command block's block entity, with the fields
// BDS keeps. Its mode is its block's. Set fields only on the owner of the chunk, then call
// Changed. Get one with CommandBlockAt.
type CommandBlock struct {
	s     *Host
	chunk world.ChunkHandle
	// saved keeps the saved keys Helix does not read, written back as they were.
	saved map[string]any
	// Command is the command text, trimmed when set from the editor; "" runs nothing.
	Command string
	// CustomName is the name set in the editor, "" for none: the name the command runs as.
	CustomName string
	// LastOutput is the first line of the last run's output (a translation key or text),
	// with LastOutputParams its parameters; kept only while TrackOutput is on.
	LastOutput       string
	LastOutputParams []string
	// TrackOutput keeps the last output for the editor's Previous Output box; on by default.
	TrackOutput bool
	// SuccessCount is the last run's success count, 0 for a failure or no run: what a
	// comparator reads (at most 15) and what a conditional block in front checks.
	SuccessCount int32
	// TickDelay is the delay in ticks: before a run when power arrives (unless
	// ExecuteOnFirstTick), between a repeating block's runs, and before a chain block's run.
	TickDelay int32
	// ExecuteOnFirstTick runs on the next tick when power arrives, not after TickDelay.
	ExecuteOnFirstTick bool
	// Version is BDS's command version, 39 for anything typed now.
	Version int32
	// LastExecution is the world tick of the last run, BDS's guard against a block running
	// twice in one tick.
	LastExecution int64
	// powered is the last redstone state: true while the block has signal over 0.
	powered bool
	// auto is Always Active: it runs without redstone. BDS keeps it inverted, as needs-redstone.
	auto bool
	// conditionMet caches whether the block behind succeeded, for a conditional block; it is
	// refreshed when a run is scheduled and on chain steps, as BDS.
	conditionMet bool
	// lpMode, lpConditional and lpRedstone snapshot the mode, conditional bit and
	// needs-redstone after each run while TrackOutput is on (BDS's LP keys).
	lpMode                    int32
	lpConditional, lpRedstone bool
	// dirty marks a change not yet saved and sent: flush sends it once.
	dirty bool
	// loaded is set once the block has had BDS's after-load step, or was placed fresh.
	loaded bool
}

// newCommandBlock is a fresh command block as BDS constructs one: tracking output, needing
// redstone.
func (s *Host) newCommandBlock() *CommandBlock {
	return &CommandBlock{s: s, TrackOutput: true, Version: commandBlockVersion, loaded: true}
}

// CommandBlockAt returns the command block entity at pos. Runs: owner of the chunk.
func CommandBlockAt(r *world.Region, pos cube.Pos) (*CommandBlock, bool) {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return nil, false
	}
	cb, ok := be.(*CommandBlock)
	return cb, ok
}

// commandMode is the mode of a command block state; false for any other block.
func (s *Host) commandMode(block uint32) (int32, bool) {
	switch s.reg.Blocks.Name(block) {
	case blockname.CommandBlock:
		return CommandModeImpulse, true
	case blockname.RepeatingCommandBlock:
		return CommandModeRepeating, true
	case blockname.ChainCommandBlock:
		return CommandModeChain, true
	}
	return 0, false
}

// commandFacing is a command block state's facing_direction as a face (down for a bad value).
func (s *Host) commandFacing(block uint32) cube.Face {
	v, _ := s.reg.Blocks.States(block)[statename.FacingDirection].(int32)
	if v < 0 || v > int32(cube.FaceEast) {
		return cube.FaceDown
	}
	return cube.Face(v)
}

// commandConditional reports a command block state's conditional_bit.
func (s *Host) commandConditional(block uint32) bool {
	v, _ := s.reg.Blocks.States(block)[statename.ConditionalBit].(uint8)
	return v != 0
}

// BindBlockEntity keeps the chunk the block is in.
func (cb *CommandBlock) BindBlockEntity(h world.ChunkHandle) { cb.chunk = h }

// BlockEntityPlaced marks a placed block as past BDS's after-load step: a new block needs
// redstone, so nothing is scheduled.
func (cb *CommandBlock) BlockEntityPlaced(*world.Region, cube.Pos) { cb.loaded = true }

// KeepBlockEntity keeps the block entity when the block becomes another command block mode,
// as the editor's mode change does.
func (cb *CommandBlock) KeepBlockEntity(block uint32) bool {
	_, ok := cb.s.commandMode(block)
	return ok
}

// TickBlockEntity runs BDS's after-load step once for a block read from the world: an Always
// Active block not powered schedules its run, so it runs again after its chunk loads, as BDS.
// Runs: owner of the region.
func (cb *CommandBlock) TickBlockEntity(r *world.Region, pos cube.Pos) {
	if cb.loaded {
		return
	}
	cb.loaded = true
	if block, ok := r.Block(pos, 0); ok && cb.auto {
		cb.s.setCommandAuto(r, pos, block, cb)
	}
}

// ComparatorSignal is the last run's success count, as BDS's command block gives a comparator,
// held to a redstone strength.
func (cb *CommandBlock) ComparatorSignal(*world.Region, cube.Pos) int32 {
	return min(max(cb.SuccessCount, 0), 15)
}

// Changed saves the chunk and sends the block entity to the players who see it. Runs: owner.
func (cb *CommandBlock) Changed(r *world.Region, pos cube.Pos) {
	cb.dirty = false
	cb.chunk.Changed()
	r.SendBlockEntity(pos)
}

// flush is Changed when something changed since the last one.
func (cb *CommandBlock) flush(r *world.Region, pos cube.Pos) {
	if cb.dirty {
		cb.Changed(r, pos)
	}
}

// setSuccess sets the success count, marking the block changed when it differs.
func (cb *CommandBlock) setSuccess(n int32) {
	if cb.SuccessCount != n {
		cb.SuccessCount, cb.dirty = n, true
	}
}

// clearOutput drops the last output and its parameters.
func (cb *CommandBlock) clearOutput() {
	if cb.LastOutput != "" || len(cb.LastOutputParams) != 0 {
		cb.LastOutput, cb.LastOutputParams, cb.dirty = "", nil, true
	}
}

// setOutput keeps a run's first output line when TrackOutput is on, and clears it when off,
// as BDS; the LP snapshot follows each tracked run.
func (cb *CommandBlock) setOutput(text string, params []string, mode int32, conditional bool) {
	if !cb.TrackOutput {
		cb.clearOutput()
		return
	}
	if cb.LastOutput != text || !slicesEqual(cb.LastOutputParams, params) {
		cb.LastOutput, cb.LastOutputParams, cb.dirty = text, params, true
	}
	cb.lpMode, cb.lpConditional, cb.lpRedstone = mode, conditional, !cb.auto
}

// slicesEqual reports whether two string lists hold the same strings.
func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// delay is the wait before a run that power or Always Active starts: none with
// ExecuteOnFirstTick, else TickDelay.
func (cb *CommandBlock) delay() int32 {
	if cb.ExecuteOnFirstTick {
		return 0
	}
	return cb.TickDelay
}

// loadCommandBlock brings back a saved command block as BDS reads one: missing keys keep the
// defaults, LastOutput is read only while TrackOutput is on, and a block without Version
// gets 2 if it is from the CommandJSON days, else 39.
func (s *Host) loadCommandBlock(saved map[string]any) *CommandBlock {
	cb := s.newCommandBlock()
	cb.loaded = false
	cb.saved = maps.Clone(saved)
	cb.Command, _ = saved[cbKeyCommand].(string)
	cb.CustomName, _ = saved[cbKeyCustomName].(string)
	if v, ok := saved[cbKeyTrackOutput].(uint8); ok {
		cb.TrackOutput = v != 0
	}
	if cb.TrackOutput {
		cb.LastOutput, _ = saved[cbKeyLastOutput].(string)
	}
	if list, ok := saved[cbKeyLastOutputParams].([]any); ok {
		cb.LastOutputParams = make([]string, 0, len(list))
		for _, v := range list {
			if p, ok := v.(string); ok {
				cb.LastOutputParams = append(cb.LastOutputParams, p)
			}
		}
	}
	cb.SuccessCount, _ = saved[cbKeySuccessCount].(int32)
	cb.TickDelay, _ = saved[cbKeyTickDelay].(int32)
	cb.ExecuteOnFirstTick = savedBool(saved, cbKeyExecuteOnFirstTick)
	if v, ok := saved[cbKeyVersion].(int32); ok {
		cb.Version = v
	} else if _, old := saved[cbKeyCommandJSON]; old {
		cb.Version = commandBlockVersionJSON
	}
	cb.LastExecution, _ = saved[cbKeyLastExecution].(int64)
	cb.powered = savedBool(saved, cbKeyPowered)
	cb.auto = savedBool(saved, cbKeyAuto)
	cb.conditionMet = savedBool(saved, cbKeyConditionMet)
	cb.lpMode, _ = saved[cbKeyLPCommandMode].(int32)
	cb.lpConditional = savedBool(saved, cbKeyLPConditionalMode)
	cb.lpRedstone = savedBool(saved, cbKeyLPRedstoneMode)
	for _, k := range commandBlockKeys {
		delete(cb.saved, k)
	}
	return cb
}

// savedBool reads a saved byte flag, false when missing.
func savedBool(saved map[string]any, key string) bool {
	v, _ := saved[key].(uint8)
	return v != 0
}

// SaveData is the block as BDS saves it; clients get the same.
func (cb *CommandBlock) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(cb.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = blockEntityCommandBlock
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	m[cbKeyCommand] = cb.Command
	m[cbKeyCustomName] = cb.CustomName
	m[cbKeyLastOutput] = truncateOutput(cb.LastOutput)
	params := make([]any, len(cb.LastOutputParams))
	for i, p := range cb.LastOutputParams {
		params[i] = p
	}
	m[cbKeyLastOutputParams] = params
	m[cbKeyTrackOutput] = nbtnum.Bool(cb.TrackOutput)
	m[cbKeySuccessCount] = cb.SuccessCount
	m[cbKeyTickDelay] = cb.TickDelay
	m[cbKeyExecuteOnFirstTick] = nbtnum.Bool(cb.ExecuteOnFirstTick)
	m[cbKeyVersion] = cb.Version
	m[cbKeyLastExecution] = cb.LastExecution
	m[cbKeyPowered] = nbtnum.Bool(cb.powered)
	m[cbKeyAuto] = nbtnum.Bool(cb.auto)
	m[cbKeyConditionMet] = nbtnum.Bool(cb.conditionMet)
	m[cbKeyLPCommandMode] = cb.lpMode
	m[cbKeyLPConditionalMode] = nbtnum.Bool(cb.lpConditional)
	m[cbKeyLPRedstoneMode] = nbtnum.Bool(cb.lpRedstone)
	return m
}

// truncateOutput cuts the last output to the bytes BDS saves, at a character boundary.
func truncateOutput(s string) string {
	if len(s) <= maxLastOutput {
		return s
	}
	n := maxLastOutput
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// NetworkData is the save: BDS sends clients the same compound.
func (cb *CommandBlock) NetworkData(pos cube.Pos) map[string]any { return cb.SaveData(pos) }

// useCommandBlock is the command block's use: the click is always taken, and a player who
// passes BDS's operator block check (the structure block's) gets the editor. The
// ContainerOpen of the command block type is as Helix opens the structure editor; BDS's own
// packet for it is not checked against BDS.
func (p *Player) useCommandBlock(r *world.Region, u *BlockUse) bool {
	if _, ok := CommandBlockAt(r, u.Pos); !ok || !p.mayEditStructures() {
		return true
	}
	o := windowOpening{kind: ContainerCommandBlockEditor, window: byte(protocol.ContainerTypeCommandBlock), pos: u.Pos, entity: -1}
	if !p.mayOpen(r, &o) {
		return true
	}
	if p.window.open {
		p.leaveWindow(r, false)
	}
	p.window.nextID()
	p.send(&packet.ContainerOpen{
		WindowID: p.window.id, ContainerType: o.window,
		ContainerPosition: blockPos(u.Pos), ContainerEntityUniqueID: o.entity,
	})
	p.flush()
	return true
}

// handleCommandBlockUpdate is the editor's update, in BDS's order: only from a player who
// passes the operator block check, for a command block entity at the position (no distance
// check, as BDS); anything else is ignored without a reply. The command is trimmed and a new
// text resets the success count and version, then output tracking, delay and first-tick, then
// the block becomes the mode's (facing kept, conditional_bit set), then needs-redstone (Always
// Active now schedules a run), then the name. The reply is the block change and the block
// entity. Turning output tracking off clears the last output: the editor's clear button sends
// off and then on. A command block in a minecart is not built.
func handleCommandBlockUpdate(p *Player, pk *packet.CommandBlockUpdate) {
	if !pk.Block || p.entity == nil || !p.mayEditStructures() || pk.Mode > uint32(CommandModeChain) {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	pos := toCube(pk.Position)
	cb, ok := CommandBlockAt(r, pos)
	if !ok {
		return
	}
	block, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	s := p.s
	oldMode, _ := s.commandMode(block)
	mode := int32(pk.Mode) //nolint:gosec // checked above
	cb.dirty = true
	if text := strings.TrimSpace(pk.Command); text != cb.Command {
		cb.Command, cb.Version = text, commandBlockVersion
	}
	cb.SuccessCount = 0
	cb.TrackOutput = pk.ShouldTrackOutput
	if !cb.TrackOutput {
		cb.clearOutput()
	}
	cb.TickDelay = int32(min(pk.TickDelay, math.MaxInt32)) //nolint:gosec // held to int32 above
	cb.ExecuteOnFirstTick = pk.ExecuteOnFirstTick
	if next, ok := s.commandBlockState(block, mode, pk.Conditional); ok && next != block {
		r.SetBlock(pos, 0, next)
		block = next
	}
	needed := !cb.auto
	cb.auto = !pk.NeedsRedstone
	if (needed || (mode != oldMode && mode == CommandModeRepeating)) && cb.auto {
		s.setCommandAuto(r, pos, block, cb)
	}
	cb.CustomName = pk.Name
	cb.Changed(r, pos)
}

// commandBlockState is the state of the mode's command block with block's facing and the
// conditional bit given.
func (s *Host) commandBlockState(block uint32, mode int32, conditional bool) (uint32, bool) {
	if mode < 0 || int(mode) >= len(commandModeBlocks) {
		return 0, false
	}
	blocks := s.reg.Blocks
	states := maps.Clone(blocks.States(block))
	states[statename.ConditionalBit] = nbtnum.Bool(conditional)
	return blocks.StateID(commandModeBlocks[mode], states)
}

// setCommandAuto is BDS's Always Active step: an impulse or repeating block that is not
// powered refreshes its condition and schedules its run.
func (s *Host) setCommandAuto(r *world.Region, pos cube.Pos, block uint32, cb *CommandBlock) {
	mode, ok := s.commandMode(block)
	if !ok || cb.powered || mode == CommandModeChain {
		return
	}
	s.refreshCondition(r, pos, block, cb)
	r.ScheduleTick(pos, block, cb.delay(), 0)
}

// PowerCommandBlock is redstone reaching (on) or leaving a command block, as BDS: the powered
// flag follows; losing power cancels the pending run of a block that needs redstone; the
// rising edge of an impulse or repeating block that needs redstone refreshes its condition
// and schedules its run (on the next tick with ExecuteOnFirstTick, else after TickDelay).
// A chain block only records power. Runs: owner of the region.
func (s *Host) PowerCommandBlock(r *world.Region, pos cube.Pos, on bool) {
	cb, ok := CommandBlockAt(r, pos)
	if !ok {
		return
	}
	block, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	mode, ok := s.commandMode(block)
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
	case on && !was && !cb.auto && mode != CommandModeChain:
		s.refreshCondition(r, pos, block, cb)
		r.ScheduleTick(pos, block, cb.delay(), 0)
	}
	cb.flush(r, pos)
}

// refreshCondition is BDS's condition check: met unless the block is conditional and the
// block behind it (against its facing) is no command block with a success count over 0.
func (s *Host) refreshCondition(r *world.Region, pos cube.Pos, block uint32, cb *CommandBlock) {
	met := true
	if s.commandConditional(block) {
		behind, ok := CommandBlockAt(r, pos.Side(s.commandFacing(block).Opposite()))
		met = ok && behind.SuccessCount > 0
	}
	if met != cb.conditionMet {
		cb.conditionMet, cb.dirty = met, true
	}
}

// TickCommandBlock is a command block's scheduled tick, as BDS: an impulse block runs if its
// cached condition holds and then walks its chain; a repeating block does the same with the
// condition refreshed after it is read (so a conditional repeater follows one run late) and
// schedules its next run after TickDelay while powered or Always Active; a chain block takes
// one chain step and walks on. Runs: owner of the region.
func (s *Host) TickCommandBlock(r *world.Region, pos cube.Pos, block uint32) {
	cb, ok := CommandBlockAt(r, pos)
	if !ok {
		return
	}
	mode, ok := s.commandMode(block)
	if !ok {
		return
	}
	if mode == CommandModeChain {
		if (cb.powered || cb.auto) && s.chainStep(r, pos, block, cb, true) {
			s.walkChain(r, pos, block)
		}
		return
	}
	met := cb.conditionMet
	if mode == CommandModeRepeating {
		s.refreshCondition(r, pos, block, cb)
	}
	switch {
	case met:
		ran := true
		if cb.Command == "" {
			cb.setSuccess(0)
		} else {
			ran = s.runCommandBlock(r, pos, block, cb)
		}
		cb.flush(r, pos)
		if ran {
			s.walkChain(r, pos, block)
		}
	case s.commandConditional(block):
		cb.setSuccess(0)
	}
	cb.flush(r, pos)
	if mode != CommandModeRepeating || (!cb.powered && !cb.auto) {
		return
	}
	// The command may have changed the block: only a repeating block still there goes on.
	if now, ok := r.Block(pos, 0); ok {
		if m, ok := s.commandMode(now); ok && m == CommandModeRepeating {
			r.ScheduleTick(pos, now, cb.TickDelay, 0)
		}
	}
}

// walkChain is BDS's chain walk from the block at pos: each step goes to the block it points
// at, which must be a chain command block, for at most maxCommandChainLength steps. A chain
// block that is neither powered nor Always Active is passed over; the walk stops where a step
// says so.
func (s *Host) walkChain(r *world.Region, pos cube.Pos, block uint32) {
	for budget := s.rules().MaxCommandChainLength; budget > 0; budget-- {
		pos = pos.Side(s.commandFacing(block))
		next, ok := r.Block(pos, 0)
		if !ok {
			return
		}
		if mode, ok := s.commandMode(next); !ok || mode != CommandModeChain {
			return
		}
		cb, ok := CommandBlockAt(r, pos)
		if !ok {
			return
		}
		if (cb.powered || cb.auto) && !s.chainStep(r, pos, next, cb, false) {
			return
		}
		block = next
	}
}

// chainStep is one chain block's turn, as BDS: one with a TickDelay reached by a walk
// schedules its own tick and stops the walk (it walks on from that tick); else its condition
// is refreshed and, if met, it runs, a run refused (rule off, already ran this tick) stopping
// the walk; a conditional block whose condition fails gets success count 0. It reports
// whether the walk goes on.
func (s *Host) chainStep(r *world.Region, pos cube.Pos, block uint32, cb *CommandBlock, ownTick bool) bool {
	if !ownTick && cb.TickDelay > 0 {
		r.ScheduleTick(pos, block, cb.TickDelay, 0)
		return false
	}
	s.refreshCondition(r, pos, block, cb)
	goOn := true
	switch {
	case cb.conditionMet:
		goOn = s.runCommandBlock(r, pos, block, cb)
	case s.commandConditional(block):
		cb.setSuccess(0)
	}
	cb.flush(r, pos)
	return goOn
}

// runCommandBlock runs the block's command as BDS: refused (false, the chain stops) when the
// commandblocksenabled rule is off (success count 0) or the block already ran this tick. An
// empty command counts as a run with success count 0. "searge" and "help" are BDS's easter
// eggs. Otherwise the command runs as the block's source, its success count is kept, its first
// output line becomes LastOutput while TrackOutput is on, and with commandblockoutput on its
// successes are shown to operators.
func (s *Host) runCommandBlock(r *world.Region, pos cube.Pos, block uint32, cb *CommandBlock) bool {
	if !s.rules().CommandBlocksEnabled {
		cb.setSuccess(0)
		return false
	}
	now := r.CurrentTick()
	if cb.LastExecution == now {
		return false
	}
	cb.LastExecution = now
	mode, _ := s.commandMode(block)
	conditional := s.commandConditional(block)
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
	if s.commands == nil {
		cb.setSuccess(0)
		cb.setOutput("", nil, mode, conditional)
		return true
	}
	src := &CommandBlockSource{h: s, r: r, d: r.Dimension(), pos: pos, name: cb.runName()}
	out := s.commands.Execute(src, text)
	cb.setSuccess(int32(min(out.Successes(), math.MaxInt32))) //nolint:gosec // held to int32
	msgs := out.Messages()
	if len(msgs) > 0 {
		cb.setOutput(msgs[0].Text, msgs[0].Params, mode, conditional)
	} else {
		cb.setOutput("", nil, mode, conditional)
	}
	if s.rules().CommandBlockOutput {
		s.tellOperators(src.name, msgs)
	}
	return true
}

// runName is the name the command runs as: the custom name ending in a colour reset, else "!".
func (cb *CommandBlock) runName() string {
	if cb.CustomName != "" {
		return cb.CustomName + "§r"
	}
	return commandBlockName
}

// tellOperators shows operators online each success line of a command block's output, as BDS
// does with commandblockoutput on: in italics, "[name: message]". Failures are not shown.
// Who counts as an operator here is BDS's operator permission level (not checked against BDS
// beyond the note that it is admin level).
func (s *Host) tellOperators(name string, msgs []command.Message) {
	var lines []*packet.Text
	for _, m := range msgs {
		if !m.Success {
			continue
		}
		if m.Translate {
			lines = append(lines, &packet.Text{TextType: packet.TextTypeTranslation, NeedsTranslation: true, Message: "§o[" + name + ": %" + m.Text + "]", Parameters: m.Params})
		} else {
			lines = append(lines, &packet.Text{TextType: packet.TextTypeRaw, Message: "§o[" + name + ": " + m.Text + "]"})
		}
	}
	if len(lines) == 0 || s.global == nil {
		return
	}
	for _, pl := range s.global.online() {
		pl.Run(func(p *Player) {
			if p.abilities.Permission != PermissionOperator {
				return
			}
			for _, pk := range lines {
				p.send(pk)
			}
			p.flush()
		})
	}
}

// CommandBlockSource is a command block running its command: at the block's centre in its
// dimension, named by its custom name or "!".
type CommandBlockSource struct {
	// h is the host the block's world belongs to.
	h *Host
	// r is the region the block runs its command on.
	r *world.Region
	// d is the block's dimension.
	d *world.Dimension
	// pos is the block's position.
	pos cube.Pos
	// name is the name the block runs as.
	name string
}

// Name is the block's custom name, or "!" as BDS names a command block without one.
func (c *CommandBlockSource) Name() string { return c.name }

// Permission is the level a command block runs commands at: the host's, so it may run
// operator commands (not checked against BDS).
func (c *CommandBlockSource) Permission() command.Permission { return command.Host }

// Position is the block's centre, as BDS's command block origin.
func (c *CommandBlockSource) Position() mgl32.Vec3 {
	return mgl32.Vec3{float32(c.pos[0]) + 0.5, float32(c.pos[1]) + 0.5, float32(c.pos[2]) + 0.5}
}

// Rotation is where the block looks: nowhere in particular.
func (c *CommandBlockSource) Rotation() (yaw, pitch float32) { return 0, 0 }

// Targets resolves a selector over every player online and, for @e, the entities of the
// block's region, nearest measured from the block.
func (c *CommandBlockSource) Targets(sel command.Selector) []command.Target {
	return c.h.selectFrom(nil, sourceSight(c, sel), c.d, c.Position(), sel)
}

// Dimension is the dimension the block is in.
func (c *CommandBlockSource) Dimension() *world.Dimension { return c.d }

// BlockPos is the block's position.
func (c *CommandBlockSource) BlockPos() cube.Pos { return c.pos }
