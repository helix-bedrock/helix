package player

import (
	"maps"
	"reflect"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// What the block commands (/setblock, /fill, /clone, /testforblock) need from the engine, as
// BDS 1.26.70 does it.

// CommandBlockType is a block as a command names it: its type, with the states given.
type CommandBlockType struct {
	// ID is the block, its default state with the given states set.
	ID uint32
	// given are the states typed, in the registry's form; empty when none were.
	given map[string]any
}

// ParseCommandBlock works out the block a command names. When it cannot, key and params are
// BDS's message for why. Runs: anywhere.
func (h *Host) ParseCommandBlock(name string, states command.BlockStates) (b CommandBlockType, key string, params []string) {
	blocks := h.reg.Blocks
	id, ok := blocks.Block(name)
	if !ok {
		return b, messagekey.CommandsSetblockNotFound, []string{name}
	}
	b.ID = id
	for _, s := range states {
		old, ok := blocks.States(b.ID)[s.Name]
		if !ok {
			return b, messagekey.CommandsBlockstateStateError, []string{s.Name, name}
		}
		v, ok := stateValueAs(old, s.Value)
		if ok {
			next := maps.Clone(blocks.States(b.ID))
			next[s.Name] = v
			b.ID, ok = blocks.StateID(name, next)
		}
		if !ok {
			return b, messagekey.CommandsBlockstateValueError, []string{s.Name, name}
		}
		if b.given == nil {
			b.given = map[string]any{}
		}
		b.given[s.Name] = v
	}
	return b, "", nil
}

// stateValueAs is a typed state value in the type the registry keeps the state in; false when
// the types do not go together.
func stateValueAs(old, typed any) (any, bool) {
	switch old.(type) {
	case string:
		s, ok := typed.(string)
		return s, ok
	case int32:
		n, ok := typed.(int32)
		return n, ok
	case uint8:
		on, ok := typed.(bool)
		return boolByte(on), ok
	}
	return nil, false
}

// SameType reports whether id is a state of b's block. Runs: anywhere.
func (b CommandBlockType) SameType(h *Host, id uint32) bool {
	x, ok1 := h.reg.Blocks.Type(b.ID)
	y, ok2 := h.reg.Blocks.Type(id)
	return ok1 && ok2 && x == y
}

// Matches reports whether id is b's block with every state that was given; states left out
// match any value. Runs: anywhere.
func (b CommandBlockType) Matches(h *Host, id uint32) bool {
	if !b.SameType(h, id) {
		return false
	}
	states := h.reg.Blocks.States(id)
	for k, v := range b.given {
		if states[k] != v {
			return false
		}
	}
	return true
}

// PlaceCommandBlock sets the block at pos for a command, without telling its neighbours. What
// a container there held is lost, not dropped (replaceBlockEntity). It reports whether the world changed. Runs:
// owner of the chunk.
func (h *Host) PlaceCommandBlock(r *world.Region, pos cube.Pos, id uint32) bool {
	old, ok := r.Block(pos, 0)
	if !ok {
		return false
	}
	h.replaceBlockEntity(r, pos, old, id)
	if old == id {
		return false
	}
	if h.farm != nil && h.farm.KeepsWater(id) {
		// The water goes first and moves to the second layer, where the plant finds it.
		if water, ok := h.reg.Blocks.Block(blockname.Water); ok {
			r.SetBlock(pos, 0, water)
		}
	}
	if !r.SetBlock(pos, 0, id) {
		return false
	}
	// A door set by a command gets its upper half too.
	if up, isDoor := h.reg.Blocks.States(id)[statename.UpperBlockBit]; isDoor && up == boolByte(false) && attach.Door.Of(h.reg.Blocks, id) {
		r.SetBlock(pos.Add(cube.Pos{0, 1, 0}), 0, h.withState(id, statename.UpperBlockBit, boolByte(true)))
	}
	return true
}

// SettleCommandBlock turns a torch that a command or a structure has set without a direction to what
// holds it. What looks for its holder by itself does so a tick later (attach.Ticker.Placed); every
// other block set without support stays until a neighbour changes. Runs: owner of the chunk.
func (h *Host) SettleCommandBlock(r *world.Region, pos cube.Pos) {
	b, ok := r.Block(pos, 0)
	if !ok || h.reg.Blocks.States(b)[statename.TorchFacingDirection] != statename.ValueUnknown {
		return
	}
	if facing, turns := h.attach.CommandTorch(r, pos, h.reg.Blocks.Name(b)); turns {
		r.SetBlock(pos, 0, h.withState(b, statename.TorchFacingDirection, facing))
	}
}

// filledDelay is how many ticks after /fill set it a block that takes random ticks gets a queued one.
const filledDelay = 1

// TickFilledBlock gives a block /fill has set the queued tick BDS gives every block that takes
// random ticks, once its neighbours were told: a sapling, crop, mushroom, flower pot or lantern of
// copper without a hold breaks. Runs: owner of the chunk.
func (h *Host) TickFilledBlock(r *world.Region, pos cube.Pos) {
	if b, ok := r.Block(pos, 0); ok && h.takesRandomTicks(b) {
		r.ScheduleTick(pos, b, filledDelay, 0)
	}
}

// takesRandomTicks reports whether block is of a kind that takes random ticks on BDS. Some do
// nothing in one, so the world gives them none (world.BlockTicker's RandomTicks): copper that is
// waxed or fully oxidized, an empty flower pot and the plants farm.IdleRandomTicks names. Measured
// on BDS: these break in the tick after /fill set them without a hold. Safe from any goroutine.
func (h *Host) takesRandomTicks(block uint32) bool {
	if h.blocks != nil && h.blocks.RandomTicks(block, 0) || farm.IdleRandomTicks(h.reg.Blocks.Name(block)) {
		return true
	}
	_, isCopper := h.coppers.Of(block)
	return isCopper || h.reg.Blocks.Name(block) == blockname.FlowerPot
}

// TellCopiedBlock has a block /clone has set look at its own place as if it had changed, once its
// neighbours were told: whatever has no hold breaks, but for a soul torch or a crystal, which look
// only at their holder. Measured on BDS. Runs: owner of the chunk.
func (h *Host) TellCopiedBlock(r *world.Region, pos cube.Pos) {
	if b, ok := r.Block(pos, 0); ok && h.blocks != nil && b != h.reg.Blocks.Air() {
		h.blocks.NeighbourChanged(r, pos, pos, b, 0)
	}
}

// halfAlone reports whether block at pos is half of a door, a bed or a double plant without its
// other half, or a piston's arm without its piston. One in a chunk that is not loaded counts as there. Runs: owner of the chunk.
func (h *Host) halfAlone(r *world.Region, pos cube.Pos, block uint32) bool {
	blocks := h.reg.Blocks
	if h.circuits.ArmAlone != nil && h.circuits.ArmAlone(r, pos, block) {
		return true
	}
	if blockuse.IsBed(blocks, block) {
		return !blockuse.BedWhole(blocks, r, pos, block)
	}
	if !attach.Door.Of(blocks, block) && (h.farm == nil || !h.farm.IsDoublePlant(block)) {
		return false
	}
	upper, other := blocks.States(block)[statename.UpperBlockBit], pos.Side(cube.FaceUp)
	if upper == boolByte(true) {
		other = pos.Side(cube.FaceDown)
	}
	b, ok := r.Block(other, 0)
	return ok && (blocks.Name(b) != blocks.Name(block) || blocks.States(b)[statename.UpperBlockBit] == upper)
}

// DestroyCommandBlock breaks the block at pos with its drops, for a command's destroy mode.
// Runs: owner of the chunk.
func (h *Host) DestroyCommandBlock(r *world.Region, pos cube.Pos) {
	if b, ok := r.Block(pos, 0); ok && b != h.reg.Blocks.Air() {
		h.FallBlock(r, pos, b)
	}
}

// BlockCopy is one block as /clone copies it.
type BlockCopy struct {
	// Block and Extra are the block and what is in its second layer.
	Block, Extra uint32
	// from is where it was copied.
	from cube.Pos
	// data is the block entity's saved fields, nil for none; ticks are its waiting ticks.
	data  map[string]any
	ticks []int32
}

// CopyBlock reads the block at pos for a clone; false when r does not hold it. Runs: owner
// of the chunk.
func (h *Host) CopyBlock(r *world.Region, pos cube.Pos) (BlockCopy, bool) {
	b, ok := r.Block(pos, 0)
	if !ok {
		return BlockCopy{}, false
	}
	c := BlockCopy{Block: b, from: pos, ticks: r.AppendTickDelays(nil, pos)}
	c.Extra, _ = r.Block(pos, 1)
	if be, ok := r.BlockEntity(pos); ok {
		c.data = be.SaveData(pos)
	}
	return c, true
}

// PasteBlock puts a copied block at pos, block entity and waiting ticks included, without
// telling its neighbours. It reports whether the block could be set. Runs: owner of the chunk.
func (h *Host) PasteBlock(r *world.Region, pos cube.Pos, c BlockCopy) bool {
	if old, ok := r.Block(pos, 0); ok {
		h.replaceBlockEntity(r, pos, old, c.Block)
	}
	// The water goes first: a sea pickle or a coral fan set without it is dead.
	r.SetBlock(pos, 1, c.Extra)
	if !r.SetBlock(pos, 0, c.Block) {
		return false
	}
	r.SetBlock(pos, 1, c.Extra)
	if c.data != nil {
		saved := maps.Clone(c.data)
		saved[nbtkey.X], saved[nbtkey.Y], saved[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
		if x, ok := saved[nbtkey.PairX].(int32); ok {
			// A double chest's halves stay each other's.
			z, _ := saved[nbtkey.PairZ].(int32)
			saved[nbtkey.PairX], saved[nbtkey.PairZ] = x+int32(pos[0]-c.from[0]), z+int32(pos[2]-c.from[2]) //nolint:gosec // block coordinates fit int32
		}
		if be, ok := h.blockEntityMaker(r).Load(pos, saved); ok {
			r.SetBlockEntity(pos, be)
			r.SendBlockEntity(pos)
		}
	}
	for _, t := range c.ticks {
		r.ScheduleTick(pos, c.Block, t, 0)
	}
	return true
}

// ClearCopied empties the place a moved block came from, dropping nothing. BDS also drops what a campfire
// or a decorated pot held there, which the moved block still holds: Helix's own rule, beyond BDS, is that
// no command doubles items. Runs: owner of
// the chunk.
func (h *Host) ClearCopied(r *world.Region, pos cube.Pos) {
	r.TakeBlockEntity(pos)
	r.SetBlock(pos, 1, h.reg.Blocks.Air())
	r.SetBlock(pos, 0, h.reg.Blocks.Air())
}

// SameBlockData reports whether the block entities at a and b save the same fields, their
// places apart; a place without one matches any. Runs: owner of both chunks.
func (h *Host) SameBlockData(r *world.Region, a, b cube.Pos) bool {
	x, ok1 := r.BlockEntity(a)
	y, ok2 := r.BlockEntity(b)
	if !ok1 || !ok2 {
		return true
	}
	dx, dy := maps.Clone(x.SaveData(a)), maps.Clone(y.SaveData(b))
	for _, k := range [...]string{nbtkey.X, nbtkey.Y, nbtkey.Z} {
		delete(dx, k)
		delete(dy, k)
	}
	return reflect.DeepEqual(dx, dy)
}
