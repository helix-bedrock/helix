package player

import (
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/commandblock"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Command block modes, BDS's numbering, used in the CommandBlockUpdate packet too.
const (
	// CommandModeImpulse is commandblock.Impulse.
	CommandModeImpulse = commandblock.Impulse
	// CommandModeRepeating is commandblock.Repeating.
	CommandModeRepeating = commandblock.Repeating
	// CommandModeChain is commandblock.Chain.
	CommandModeChain = commandblock.Chain
)

// ContainerCommandBlockEditor is a command block's editor screen, with no slots.
const ContainerCommandBlockEditor = ContainerStructureEditor + 1

// CommandBlock is a command block's block entity; see commandblock.Block.
type CommandBlock = commandblock.Block

// CommandBlockAt returns the command block entity at pos. Runs: owner of the chunk.
func CommandBlockAt(r *world.Region, pos cube.Pos) (*CommandBlock, bool) {
	return commandblock.At(r, pos)
}

// useCommandBlock is the command block's use: the click is always taken, and a player who
// passes BDS's operator block check (the structure block's) gets the editor. The
// ContainerOpen of the command block type is as Helix opens the structure editor; BDS's own
// packet for it is not checked against BDS.
func (p *Player) useCommandBlock(r *world.Region, u *BlockUse) bool {
	if _, ok := CommandBlockAt(r, u.Pos); ok && p.mayEditStructures() {
		p.openCommandEditor(r, &windowOpening{window: byte(protocol.ContainerTypeCommandBlock), pos: u.Pos, entity: -1})
	}
	return true
}

// openCommandEditor opens the command editor o describes, of a block or of a cart.
func (p *Player) openCommandEditor(r *world.Region, o *windowOpening) {
	o.kind = ContainerCommandBlockEditor
	if !p.mayOpen(r, o) {
		return
	}
	if p.window.open {
		p.leaveWindow(r, false)
	}
	p.window.nextID()
	p.send(&packet.ContainerOpen{
		WindowID: p.window.id, ContainerType: o.window,
		ContainerPosition: blockPos(o.pos), ContainerEntityUniqueID: o.entity,
	})
	p.flush()
}

// handleCommandBlockUpdate is the editor's update (see commandblock.Table.Edit): only from a player who
// passes the operator block check, for a command block entity at the position (no distance check, as
// BDS), or for the command block minecart it names; anything else is ignored without a reply. The reply is
// the block change and the block entity, or the cart's new data.
func handleCommandBlockUpdate(p *Player, pk *packet.CommandBlockUpdate) {
	if p.entity == nil || !p.mayEditStructures() || pk.Mode > uint32(CommandModeChain) {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	e := commandblock.Edit{
		Mode: int32(pk.Mode), Conditional: pk.Conditional, NeedsRedstone: pk.NeedsRedstone, //nolint:gosec // checked above
		Command: pk.Command, Name: pk.Name, TrackOutput: pk.ShouldTrackOutput,
		TickDelay: int32(min(pk.TickDelay, math.MaxInt32)), ExecuteOnFirstTick: pk.ExecuteOnFirstTick, //nolint:gosec // held to int32
	}
	if p.s.commands != nil && strings.TrimSpace(pk.Command) != "" {
		if wrong := p.s.commands.Check(&CommandSource{p: p}, pk.Command).Messages(); len(wrong) > 0 {
			e.Problem = &wrong[0]
		}
	}
	if !pk.Block {
		p.editCommandCart(r, pk.MinecartEntityRuntimeID, e)
		return
	}
	p.s.commandBlocks.Edit(r, toCube(pk.Position), e)
}

// PowerCommandBlock is redstone reaching (on) or leaving a command block; see commandblock.Table.Power.
// Runs: owner of the region.
func (s *Host) PowerCommandBlock(r *world.Region, pos cube.Pos, on bool) {
	s.commandBlocks.Power(r, pos, on)
}

// TickCommandBlock is a command block's scheduled tick; see commandblock.Table.Tick. Runs: owner of the
// region.
func (s *Host) TickCommandBlock(r *world.Region, pos cube.Pos, block uint32) {
	s.commandBlocks.Tick(r, pos, block, commandRunner{s})
}

// commandRunner runs the commands of the command blocks of s's world.
type commandRunner struct{ s *Host }

// Rules are the world's game rules now.
func (c commandRunner) Rules() *gamerule.Rules { return c.s.rules() }

// RunCommand runs text as the block at pos and, with commandblockoutput on, shows operators its
// successes. Nothing runs on a host without commands.
func (c commandRunner) RunCommand(r *world.Region, pos cube.Pos, name, text string) (successes uint32, first command.Message) {
	return c.s.runBlockCommand(&CommandBlockSource{h: c.s, r: r, d: r.Dimension(), pos: pos, name: name}, name, text)
}

// runBlockCommand runs the text of a command block or command block minecart as src, called name: see
// commandRunner.RunCommand.
func (s *Host) runBlockCommand(src command.Source, name, text string) (successes uint32, first command.Message) {
	if s.commands == nil {
		return 0, first
	}
	out := s.commands.Execute(src, text)
	msgs := out.Messages()
	if len(msgs) > 0 {
		first = msgs[0]
	}
	if s.rules().CommandBlockOutput {
		s.tellOperators(name, msgs)
	}
	return out.Successes(), first
}

// tellOperators shows operators online each success line of a command block's output, as BDS 1.26.70
// does with commandblockoutput on: "[name: message]", grey and in italics, in each one's own language.
// Failures are not shown.
func (s *Host) tellOperators(name string, msgs []command.Message) {
	for _, m := range msgs {
		if !m.Success {
			continue
		}
		line := rawPart{Text: m.Text}
		if m.Translate {
			line = rawPart{Translate: m.Text, With: &rawMessage{}}
			for _, v := range m.Params {
				line.With.Parts = append(line.With.Parts, rawPart{Text: v})
			}
		}
		s.sendOperators(nil, rawText(rawPart{Text: "§7§o["}, rawPart{Translate: name}, rawPart{Text: ": "}, line, rawPart{Text: "]"}))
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
