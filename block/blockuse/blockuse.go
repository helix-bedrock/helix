// Package blockuse is what vanilla's doors, trapdoors, fence gates, levers and
// buttons do when used, as BDS 1.26.60 does it: their state, their sounds and
// the blocks that react later. Power itself is the circuit package's.
//
// API: advanced (block behaviour follows Minecraft versions).
package blockuse

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// States used here.
const (
	stateCardinal = direction.CardinalState
)

// repeaterDelays is how many delay settings a repeater has.
const repeaterDelays = 4

// Ticks a pressed button waits before it pops out.
const (
	buttonTicksStone = 20
	buttonTicksWood  = 30
)

// kind is the vanilla block class a block belongs to.
type kind uint8

const (
	kindNone kind = iota
	kindDoor
	kindTrapdoor
	kindGate
	kindLever
	kindButton
	kindRepeater
	kindComparator
)

// kindOf returns the class of a block state.
func kindOf(blocks *registry.Blocks, block uint32) kind {
	switch {
	case attach.Door.Of(blocks, block):
		return kindDoor
	case attach.Trapdoor.Of(blocks, block):
		return kindTrapdoor
	case attach.FenceGate.Of(blocks, block):
		return kindGate
	case attach.Button.Of(blocks, block):
		return kindButton
	}
	switch blocks.Name(block) {
	case blockname.Lever:
		return kindLever
	case blockname.PoweredRepeater, blockname.UnpoweredRepeater:
		return kindRepeater
	case blockname.PoweredComparator, blockname.UnpoweredComparator:
		return kindComparator
	}
	return kindNone
}

// Usable reports whether block is one this package gives a use to, so a click
// on it is taken even when it does nothing.
func Usable(blocks *registry.Blocks, block uint32) bool {
	return kindOf(blocks, block) != kindNone
}

// Use does what using block at pos does, for a user looking along yaw. False if
// the block did not take the click, so the held item is used instead: iron doors
// and trapdoors only react to redstone. Runs: owner of the region.
func Use(blocks *registry.Blocks, r *world.Region, pos cube.Pos, block uint32, yaw float32) bool {
	name := blocks.Name(block)
	switch kindOf(blocks, block) {
	case kindDoor:
		return name != blockname.IronDoor && useDoor(blocks, r, pos, block)
	case kindTrapdoor:
		if name == blockname.IronTrapdoor {
			return false
		}
		open := bit(blocks, block, statename.OpenBit)
		next := with(blocks, block, statename.OpenBit, flag(!open))
		setAndUpdate(r, pos, next)
		sound(blocks, r, pos, choose(open, packet.SoundEventTrapdoorClose, packet.SoundEventTrapdoorOpen), block)
	case kindGate:
		useGate(blocks, r, pos, block, yaw)
	case kindLever:
		open := bit(blocks, block, statename.OpenBit)
		setAndUpdate(r, pos, with(blocks, block, statename.OpenBit, flag(!open)))
		sound(blocks, r, pos, choose(open, packet.SoundEventButtonClickOff, packet.SoundEventButtonClickOn), block)
	case kindButton:
		if !bit(blocks, block, statename.ButtonPressedBit) {
			PressButton(blocks, r, pos, block)
		}
	case kindRepeater:
		delay, _ := blocks.States(block)[statename.RepeaterDelay].(int32)
		setAndUpdate(r, pos, with(blocks, block, statename.RepeaterDelay, (delay+1)%repeaterDelays))
	case kindComparator:
		subtract := bit(blocks, block, statename.OutputSubtractBit)
		next := with(blocks, block, statename.OutputSubtractBit, flag(!subtract))
		sound(blocks, r, pos, choose(subtract, packet.SoundEventPowerOn, packet.SoundEventPowerOff), next)
		setAndUpdate(r, pos, next)
	default:
		return false
	}
	return true
}

// WindToggle is what a wind burst does to block at pos, as BDS 1.26.60's blocks answer it
// overrides: doors (from the lower half only), trapdoors and gates
// (keeping their direction) open or close, iron ones never; levers flip;
// a button not pressed is pressed. Doors, trapdoors and gates
// stay as they are while their circuit part has power: powered reports that for a
// position (BDS's circuit component strength > 0). False if the block takes no wind.
// Runs: owner of the region.
func WindToggle(blocks *registry.Blocks, r *world.Region, pos cube.Pos, block uint32, powered func(cube.Pos) bool) bool {
	name := blocks.Name(block)
	switch kindOf(blocks, block) {
	case kindDoor:
		if name == blockname.IronDoor || bit(blocks, block, statename.UpperBlockBit) || powered(pos) {
			return false
		}
		return useDoor(blocks, r, pos, block)
	case kindTrapdoor:
		if powered(pos) {
			return false
		}
		return Use(blocks, r, pos, block, 0)
	case kindLever:
		return Use(blocks, r, pos, block, 0)
	case kindGate:
		if powered(pos) {
			return false
		}
		open := bit(blocks, block, statename.OpenBit)
		setAndUpdate(r, pos, with(blocks, block, statename.OpenBit, flag(!open)))
		sound(blocks, r, pos, choose(open, packet.SoundEventFenceGateClose, packet.SoundEventFenceGateOpen), block)
		return true
	case kindButton:
		return Use(blocks, r, pos, block, 0)
	}
	return false
}

// useGate opens or closes a gate. Opened from the side it would swing towards,
// it turns to swing away from the user.
func useGate(blocks *registry.Blocks, r *world.Region, pos cube.Pos, block uint32, yaw float32) {
	open := bit(blocks, block, statename.OpenBit)
	next := block
	if !open {
		d := direction.FromYaw(yaw)
		if c, ok := cardinal(blocks, block); ok && c == d.Opposite() {
			next = with(blocks, next, stateCardinal, d.String())
		}
	}
	setAndUpdate(r, pos, with(blocks, next, statename.OpenBit, flag(!open)))
	sound(blocks, r, pos, choose(open, packet.SoundEventFenceGateClose, packet.SoundEventFenceGateOpen), block)
}

// useDoor flips both halves of the door, whichever half was used. The lower one says whether the door is
// open; the upper one follows it.
func useDoor(blocks *registry.Blocks, r *world.Region, pos cube.Pos, block uint32) bool {
	lower, lowerPos := block, pos
	if bit(blocks, block, statename.UpperBlockBit) {
		lowerPos = pos.Side(cube.FaceDown)
		var ok bool
		if lower, ok = r.Block(lowerPos, 0); !ok || blocks.Name(lower) != blocks.Name(block) {
			return true
		}
	}
	open := bit(blocks, lower, statename.OpenBit)
	setAndUpdate(r, lowerPos, with(blocks, lower, statename.OpenBit, flag(!open)))
	upperPos := lowerPos.Side(cube.FaceUp)
	if upper, ok := r.Block(upperPos, 0); ok && blocks.Name(upper) == blocks.Name(lower) {
		r.SetBlock(upperPos, 0, with(blocks, upper, statename.OpenBit, flag(!open)))
		r.UpdateNeighbours(upperPos)
	}
	sound(blocks, r, lowerPos, choose(open, packet.SoundEventDoorClose, packet.SoundEventDoorOpen), lower)
	return true
}

// SetPowered opens or closes a door, trapdoor or fence gate because of redstone,
// if it is not that way already, with its sound. A gate keeps its direction.
// Runs: owner of the region.
func SetPowered(blocks *registry.Blocks, r *world.Region, pos cube.Pos, block uint32, on bool) {
	switch kindOf(blocks, block) {
	case kindDoor:
		lower, lowerPos := block, pos
		if bit(blocks, block, statename.UpperBlockBit) {
			lowerPos = pos.Side(cube.FaceDown)
			var ok bool
			if lower, ok = r.Block(lowerPos, 0); !ok {
				return
			}
		}
		if bit(blocks, lower, statename.OpenBit) != on {
			useDoor(blocks, r, lowerPos, lower)
		}
	case kindTrapdoor:
		if bit(blocks, block, statename.OpenBit) != on {
			setAndUpdate(r, pos, with(blocks, block, statename.OpenBit, flag(on)))
			sound(blocks, r, pos, choose(on, packet.SoundEventTrapdoorOpen, packet.SoundEventTrapdoorClose), block)
		}
	case kindGate:
		if bit(blocks, block, statename.OpenBit) != on {
			setAndUpdate(r, pos, with(blocks, block, statename.OpenBit, flag(on)))
			sound(blocks, r, pos, choose(on, packet.SoundEventFenceGateOpen, packet.SoundEventFenceGateClose), block)
		}
	}
}

// Sound plays a block's sound at its centre to everyone near.
func Sound(blocks *registry.Blocks, r *world.Region, pos cube.Pos, event string, block uint32) {
	sound(blocks, r, pos, event, block)
}

// IsDoor reports whether block is a door, which is placed in two halves.
func IsDoor(blocks *registry.Blocks, block uint32) bool {
	return kindOf(blocks, block) == kindDoor
}

// DoorFits reports whether a door may stand at pos: its upper half goes in the
// block above, which replaceable must allow, on a block that holds it up.
func DoorFits(blocks *registry.Blocks, r *world.Region, pos cube.Pos, holds DoorHold, replaceable func(block uint32) bool) bool {
	above, ok := r.Block(pos.Side(cube.FaceUp), 0)
	return ok && replaceable(above) && holdsDoor(blocks, r, pos, holds)
}

// PlaceDoor sets both halves of the door with lower state block at pos. The
// hinge goes on the side away from a neighbouring door, else on the side with
// more solid blocks. Runs: owner of the region.
func PlaceDoor(blocks *registry.Blocks, r *world.Region, pos cube.Pos, block uint32) bool {
	if !r.SetBlock(pos, 0, block) {
		return false
	}
	upper := with(blocks, block, statename.UpperBlockBit, flag(true))
	c, ok := cardinal(blocks, block)
	upper = with(blocks, upper, statename.DoorHingeBit, flag(ok && hingeOnRight(blocks, r, pos, c)))
	upperPos := pos.Side(cube.FaceUp)
	r.SetBlock(upperPos, 0, upper)
	r.UpdateNeighbours(pos)
	r.UpdateNeighbours(upperPos)
	return true
}

// hingeOnRight picks the hinge from the blocks either side of a door facing d:
// its right neighbour is the one in direction d, its left the one opposite.
func hingeOnRight(blocks *registry.Blocks, r *world.Region, pos cube.Pos, d direction.Cardinal) bool {
	side := func(f cube.Face) (door bool, solid int) {
		at := pos.Side(f)
		for range 2 {
			if b, ok := r.Block(at, 0); ok {
				door = door || IsDoor(blocks, b)
				if blocks.Properties(b).SolidMaterial {
					solid++
				}
			}
			at = at.Side(cube.FaceUp)
		}
		return door, solid
	}
	leftDoor, leftSolid := side(d.Opposite().Face())
	rightDoor, rightSolid := side(d.Face())
	if leftDoor && !rightDoor {
		return true
	}
	return rightSolid > leftSolid
}

// DoorHold reports whether the top face of block holds a door's lower half with
// BDS's full-face hold (attach.Table.HoldsDoor). Any region may call it.
type DoorHold func(block uint32) bool

// holdsDoor reports whether the block under pos holds a door up: a full-face hold
// on its top, or a grass path, as BDS. With no holds, a solid block holds it.
func holdsDoor(blocks *registry.Blocks, r *world.Region, pos cube.Pos, holds DoorHold) bool {
	b, ok := r.Block(pos.Side(cube.FaceDown), 0)
	if !ok {
		return false
	}
	if blocks.Name(b) == blockname.GrassPath {
		return true
	}
	if holds == nil {
		return blocks.Properties(b).SolidMaterial
	}
	return holds(b)
}

// doorStands reports whether a door half at pos still has its other half and,
// for a lower half, a block holding it up.
func doorStands(blocks *registry.Blocks, r *world.Region, pos cube.Pos, block uint32, holds DoorHold) bool {
	upper := bit(blocks, block, statename.UpperBlockBit)
	otherPos := pos.Side(cube.FaceUp)
	if upper {
		otherPos = pos.Side(cube.FaceDown)
	} else if !holdsDoor(blocks, r, pos, holds) {
		return false
	}
	other, ok := r.Block(otherPos, 0)
	if !ok {
		// The other half's chunk is in another region; leave the door alone.
		return true
	}
	return blocks.Name(other) == blocks.Name(block) && bit(blocks, other, statename.UpperBlockBit) != upper
}

// ButtonFeelsArrows says arrows press the button called name: wood ones, BDS's flag.
func ButtonFeelsArrows(name string) bool {
	return name != blockname.StoneButton && name != blockname.PolishedBlackstoneButton
}

// ButtonTicks is how long the button called name stays in.
func ButtonTicks(name string) int32 {
	if ButtonFeelsArrows(name) {
		return buttonTicksWood
	}
	return buttonTicksStone
}

// PressButton pushes in a button that is up: its state, its click, and the tick that pops it out.
// Runs: owner of the region.
func PressButton(blocks *registry.Blocks, r *world.Region, pos cube.Pos, block uint32) {
	next := with(blocks, block, statename.ButtonPressedBit, flag(true))
	setAndUpdate(r, pos, next)
	sound(blocks, r, pos, packet.SoundEventButtonClickOn, block)
	r.ScheduleTick(pos, next, ButtonTicks(blocks.Name(block)), 0)
}

// BreakFunc removes the block at pos with its drops, particles included, as a block that
// lost what held it. Runs: owner of the region.
type BreakFunc func(r *world.Region, pos cube.Pos, block uint32)

// doorBreakDelay is how many ticks after losing its support or other half a door half
// breaks, as BDS queues it.
const doorBreakDelay = 1

// Ticker adds the blocks that react later to another BlockTicker: buttons pop
// out, doors fall apart.
type Ticker struct {
	world.BlockTicker
	// blocks is the block registry the states are read from.
	blocks *registry.Blocks
	// brk breaks a door half that lost its hold, with its drops; nil removes it with
	// particles only.
	brk BreakFunc
	// doorHold says which blocks hold a door up; nil means any solid block.
	doorHold DoorHold
	// ores are the redstone ores, whose lit ones go out.
	ores Ores
}

// SetBreak sets what breaks a door half that lost its support or other half: as BDS, it
// goes with its drops (the lower half's door item). Call it before the world runs.
func (t *Ticker) SetBreak(fn BreakFunc) { t.brk = fn }

// SetDoorHold sets which blocks hold a door's lower half up. Call it before the world runs.
func (t *Ticker) SetDoorHold(fn DoorHold) { t.doorHold = fn }

// NewTicker returns a Ticker that hands everything else to next.
func NewTicker(blocks *registry.Blocks, next world.BlockTicker) *Ticker {
	return &Ticker{BlockTicker: next, blocks: blocks, ores: OresOf(blocks)}
}

// orePair is one redstone ore: its state at rest and its lit one.
type orePair struct{ dark, lit uint32 }

// Ores are the redstone ores, matching BDS 1.26.70: one that is stood on, clicked or hit lights up,
// and a lit one goes out in its next random tick, always. The zero value has none.
type Ores []orePair

// OresOf finds the redstone ores in blocks. Safe from any goroutine.
func OresOf(blocks *registry.Blocks) Ores {
	var o Ores
	for dark, lit := range map[string]string{
		blockname.RedstoneOre: blockname.LitRedstoneOre, blockname.DeepslateRedstoneOre: blockname.LitDeepslateRedstoneOre,
	} {
		d, okDark := blocks.Block(dark)
		l, okLit := blocks.Block(lit)
		if okDark && okLit {
			o = append(o, orePair{dark: d, lit: l})
		}
	}
	return o
}

// Light lights the redstone ore at pos; any other block, and an ore that is lit, stays as it is. Runs:
// owner of the region.
func (o Ores) Light(r *world.Region, pos cube.Pos) {
	b, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	for _, p := range o {
		if b == p.dark {
			setAndUpdate(r, pos, p.lit)
			return
		}
	}
}

// goneOut is the ore the lit ore block turns into, false for any other block.
func (o Ores) goneOut(block uint32) (uint32, bool) {
	for _, p := range o {
		if block == p.lit {
			return p.dark, true
		}
	}
	return 0, false
}

// RandomTicks takes the lit redstone ores' random ticks and the next ticker's.
func (t *Ticker) RandomTicks(block uint32, layer uint8) bool {
	_, lit := t.ores.goneOut(block)
	return layer == 0 && lit || t.BlockTicker.RandomTicks(block, layer)
}

// RandomTick puts out a lit redstone ore, and is the next ticker's for every other block.
func (t *Ticker) RandomTick(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if dark, lit := t.ores.goneOut(block); lit && layer == 0 {
		setAndUpdate(r, pos, dark)
		return
	}
	t.BlockTicker.RandomTick(r, pos, block, layer)
}

// QueuedTick pops a pressed button out and breaks a door half that still has no hold.
func (t *Ticker) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
	if IsDoor(t.blocks, block) {
		if now, ok := r.Block(pos, 0); ok && IsDoor(t.blocks, now) && !doorStands(t.blocks, r, pos, now, t.doorHold) {
			t.breakDoor(r, pos, now)
		}
		return
	}
	if kindOf(t.blocks, block) != kindButton {
		t.BlockTicker.QueuedTick(r, pos, block)
		return
	}
	now, ok := r.Block(pos, 0)
	if !ok || kindOf(t.blocks, now) != kindButton || !bit(t.blocks, now, statename.ButtonPressedBit) {
		return
	}
	setAndUpdate(r, pos, with(t.blocks, now, statename.ButtonPressedBit, flag(false)))
	sound(t.blocks, r, pos, packet.SoundEventButtonClickOff, now)
}

// NeighbourChanged queues the break of a door half that lost its other half or its
// support, one tick on as BDS does, unless one is queued already.
func (t *Ticker) NeighbourChanged(r *world.Region, pos, from cube.Pos, block uint32, layer uint8) {
	if layer == 0 && IsBed(t.blocks, block) {
		if from == BedOther(t.blocks, pos, block) && !BedWhole(t.blocks, r, pos, block) {
			setAndUpdate(r, pos, t.blocks.Air())
			return
		}
		t.BlockTicker.NeighbourChanged(r, pos, from, block, layer)
		return
	}
	if layer != 0 || !IsDoor(t.blocks, block) || doorStands(t.blocks, r, pos, block, t.doorHold) {
		t.BlockTicker.NeighbourChanged(r, pos, from, block, layer)
		return
	}
	if !r.HasScheduledTick(pos, block) {
		r.ScheduleTick(pos, block, doorBreakDelay, 0)
	}
}

// breakDoor removes a door half that lost its hold, with its drops when a BreakFunc is set.
func (t *Ticker) breakDoor(r *world.Region, pos cube.Pos, block uint32) {
	if t.brk != nil {
		t.brk(r, pos, block)
		return
	}
	setAndUpdate(r, pos, t.blocks.Air())
	r.Broadcast(pos, &packet.LevelEvent{
		EventType: packet.LevelEventParticlesDestroyBlock, Position: centre(pos),
		EventData: int32(t.blocks.Hash(block)), //nolint:gosec // hashes are sent as int32
	}, nil)
}

// setAndUpdate sets a block and tells its neighbours.
func setAndUpdate(r *world.Region, pos cube.Pos, block uint32) {
	if old, ok := r.Block(pos, 0); ok && old != block && r.SetBlock(pos, 0, block) {
		r.UpdateNeighbours(pos)
	}
}

// sound plays a block's sound at its centre to everyone near.
func sound(blocks *registry.Blocks, r *world.Region, pos cube.Pos, event string, block uint32) {
	r.Broadcast(pos, &packet.LevelSoundEvent{
		SoundType: event, Position: centre(pos),
		ExtraData: int32(blocks.Hash(block)), //nolint:gosec // hashes are sent as int32
	}, nil)
}

// centre is the middle of the block at pos.
func centre(pos cube.Pos) mgl32.Vec3 {
	return mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + 0.5, float32(pos[2]) + 0.5}
}

// choose returns a if c, else b.
func choose(c bool, a, b string) string {
	if c {
		return a
	}
	return b
}

// flag is a bit state's value.
func flag(on bool) uint8 {
	if on {
		return 1
	}
	return 0
}

// bit reports a bit state, false if block does not have it.
func bit(blocks *registry.Blocks, block uint32, key string) bool {
	v, _ := blocks.States(block)[key].(uint8)
	return v != 0
}

// cardinal is a block's direction; false if it has none.
func cardinal(blocks *registry.Blocks, block uint32) (direction.Cardinal, bool) {
	v, _ := blocks.States(block)[stateCardinal].(string)
	return direction.Parse(v)
}

// with returns block with one state changed, or block if it has no such state.
func with(blocks *registry.Blocks, block uint32, key string, v any) uint32 {
	states := blocks.States(block)
	if _, ok := states[key]; !ok {
		return block
	}
	next := maps.Clone(states)
	next[key] = v
	id, ok := blocks.StateID(blocks.Name(block), next)
	if !ok {
		return block
	}
	return id
}

// Next is the ticker this one hands every call it does not take to.
func (t *Ticker) Next() world.BlockTicker { return t.BlockTicker }

// PassesNeighbour reports whether block on layer is neither a bed nor a door, so
// NeighbourChanged only hands it on.
func (t *Ticker) PassesNeighbour(block uint32, layer uint8) bool {
	return layer != 0 || !IsBed(t.blocks, block) && !IsDoor(t.blocks, block)
}

// PassesPlaced reports true: this ticker has no Placed of its own.
func (*Ticker) PassesPlaced(uint32, uint8) bool { return true }

// PassesQueued implements world.ChainLink: only doors and buttons tick.
func (t *Ticker) PassesQueued(block uint32) bool {
	return !IsDoor(t.blocks, block) && kindOf(t.blocks, block) != kindButton
}
