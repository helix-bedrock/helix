package player

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"

	"github.com/helix-bedrock/helix/block/commandblock"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

// commandCartSlots is the container size clients are told of a command block minecart.
const commandCartSlots int32 = 1

// The component groups of entities/command_block_minecart.json.
const (
	// groupCommandInactive is on every cart: it waits for a powered activator rail.
	groupCommandInactive = "minecraft:command_block_inactive"
	// groupCommandActive comes on with the power.
	groupCommandActive = "minecraft:command_block_active"
)

// openCommandCart opens the command editor of the cart for a player who may edit command blocks.
func (p *Player) openCommandCart(m *Minecart) {
	r := p.entity.Region()
	if r == nil || m.gone || m.entity.Region() != r || !p.mayEditStructures() {
		return
	}
	p.openCommandEditor(r, &windowOpening{
		window: byte(protocol.ContainerTypeCommandBlock), pos: world.BlockAt(m.entity.Position()), entity: m.entity.UniqueID(),
	})
}

// commandData adds what clients show of the cart's command block to its metadata. BDS puts the last output
// into English words there; Helix has only the keys of the game's messages.
func (m *Minecart) commandData(meta protocol.EntityMetadata) {
	c := m.command
	if c == nil {
		return
	}
	meta[protocol.EntityDataKeyContainerType] = byte(protocol.ContainerTypeCommandBlock)
	meta[protocol.EntityDataKeyContainerSize] = commandCartSlots
	meta[protocol.EntityDataKeyName] = c.CustomName
	meta[protocol.EntityDataKeyFilteredName] = c.CustomName
	meta[protocol.EntityDataKeyHasCommandBlock] = byte(1)
	meta[protocol.EntityDataKeyCommandName] = c.Command
	meta[protocol.EntityDataKeyLastCommandOutput] = c.ShownOutput()
	meta[protocol.EntityDataKeyTrackCommandOutput] = nbtnum.Bool(c.TrackOutput)
	meta[protocol.EntityDataKeyCommandBlockTickDelay] = c.TickDelay
	meta[protocol.EntityDataKeyCommandBlockExecuteOnFirstTick] = nbtnum.Bool(c.ExecuteOnFirstTick)
}

// saveCommand saves the command block, the name it gives the cart, and the component groups by which BDS
// knows that the cart waits for a rail or runs.
func (m *Minecart) saveCommand(data map[string]any) {
	m.command.Save(data)
	data[mobKeyCustomNameVisible] = nbtnum.Bool(m.command.CustomName != "")
	groups := []definition.StackEntry{{Group: groupCommandInactive, Added: true}}
	if m.command.Ticking() {
		groups = append(groups, definition.StackEntry{Group: groupCommandActive, Added: true})
	}
	data[KeyDefinitions] = stackData(m.spec.id, groups)
}

// editCommandCart is the editor's update for the command block minecart with the runtime ID, anywhere in
// the player's region r: BDS checks no distance.
func (p *Player) editCommandCart(r *world.Region, id uint64, e commandblock.Edit) {
	p.touching = r.AppendEntities(p.touching[:0])
	defer clear(p.touching)
	for _, o := range p.touching {
		if o.RuntimeID() != id {
			continue
		}
		if m, ok := o.Owner().(*Minecart); ok && m.command != nil && !m.gone {
			m.command.Edit(e)
			m.sendCommand()
		}
		return
	}
}

// tickCommand runs the cart's command while it is on a powered activator rail, as itself.
func (m *Minecart) tickCommand(r *world.Region, pos mgl32.Vec3) {
	on, _ := m.activator(r, pos)
	m.command.Tick(r, on, m.s.rules(), func(name, text string) (uint32, command.Message) {
		return m.s.runBlockCommand(&actorSource{h: m.s, t: EntityTarget{e: m.entity}, name: name, level: command.Host}, name, text)
	})
	m.sendCommand()
}

// showCommand notes that clients see the cart's command block as it is, before the cart is shown.
func (m *Minecart) showCommand() {
	m.shown = protocol.EntityMetadata{}
	m.commandData(m.shown)
}

// sendCommand shows who sees the cart what changed of its command block.
func (m *Minecart) sendCommand() {
	if m.gone || !m.command.TakeChange() {
		return
	}
	now := protocol.EntityMetadata{}
	m.commandData(now)
	changed := maps.Clone(now)
	maps.DeleteFunc(changed, func(k uint32, v any) bool { return m.shown[k] == v })
	m.shown = now
	if len(changed) > 0 {
		m.entity.Send(actorData(m.entity.RuntimeID(), changed))
	}
}
