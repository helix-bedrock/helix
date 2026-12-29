package player

import (
	"math"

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

// handleCommandBlockUpdate is the editor's update (see commandblock.Table.Edit): only from a player who
// passes the operator block check, for a command block entity at the position (no distance check, as
// BDS); anything else is ignored without a reply. The reply is the block change and the block entity. A
// command block in a minecart is not built.
func handleCommandBlockUpdate(p *Player, pk *packet.CommandBlockUpdate) {
	if !pk.Block || p.entity == nil || !p.mayEditStructures() || pk.Mode > uint32(CommandModeChain) {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	p.s.commandBlocks.Edit(r, toCube(pk.Position), commandblock.Edit{
		Mode: int32(pk.Mode), Conditional: pk.Conditional, NeedsRedstone: pk.NeedsRedstone, //nolint:gosec // checked above
		Command: pk.Command, Name: pk.Name, TrackOutput: pk.ShouldTrackOutput,
		TickDelay: int32(min(pk.TickDelay, math.MaxInt32)), ExecuteOnFirstTick: pk.ExecuteOnFirstTick, //nolint:gosec // held to int32
	})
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
	if c.s.commands == nil {
		return 0, first
	}
	out := c.s.commands.Execute(&CommandBlockSource{h: c.s, r: r, d: r.Dimension(), pos: pos, name: name}, text)
	msgs := out.Messages()
	if len(msgs) > 0 {
		first = msgs[0]
	}
	if c.s.rules().CommandBlockOutput {
		c.s.tellOperators(name, msgs)
	}
	return out.Successes(), first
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
