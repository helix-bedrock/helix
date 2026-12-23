package player

import (
	"slices"

	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// PistonExtendEvent is a piston about to push out. Cancel it and the piston stays in, as a
// blocked one does, trying again every redstone tick while it has power.
type PistonExtendEvent struct {
	Cancellable
	Region *world.Region
	Pos    cube.Pos
	// Facing is the way the piston points, the way the blocks move.
	Facing cube.Face
	Sticky bool
	// Blocks is the blocks that move one block along Facing, Breaks the blocks in the way
	// that break and drop. They are the event's own copies.
	Blocks, Breaks []cube.Pos
}

// OnPistonExtend listens to pistons pushing out.
func OnPistonExtend(s *Setup, fn func(e *PistonExtendEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.pistonExtendEv, fn, p, opts...)
}

// PistonRetractEvent is a piston about to pull its arm in, a sticky piston with the blocks
// stuck to it. Cancel it and the piston stays out, trying again every redstone tick while it
// has no power.
type PistonRetractEvent struct {
	Cancellable
	Region *world.Region
	Pos    cube.Pos
	// Facing is the way the piston points: what it pulls moves the other way.
	Facing cube.Face
	Sticky bool
	// Blocks is the blocks a sticky piston pulls one block back towards it, Breaks the blocks
	// in their way that break and drop; both empty when it pulls nothing. They are the
	// event's own copies.
	Blocks, Breaks []cube.Pos
}

// OnPistonRetract listens to pistons pulling in.
func OnPistonRetract(s *Setup, fn func(e *PistonRetractEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.pistonRetractEv, fn, p, opts...)
}

// Instrument is what a note block plays, BDS's numbers.
type Instrument uint8

// The instruments: the block under the note block picks one, a mob head on top of it
// another. The heads play one sound whatever the note.
const (
	InstrumentHarp Instrument = iota
	InstrumentBassDrum
	InstrumentSnare
	InstrumentHat
	InstrumentBass
	InstrumentFlute
	InstrumentBell
	InstrumentGuitar
	InstrumentChime
	InstrumentXylophone
	InstrumentIronXylophone
	InstrumentCowBell
	InstrumentDidgeridoo
	InstrumentBit
	InstrumentBanjo
	InstrumentPling
	InstrumentTrumpet
	InstrumentTrumpetExposed
	InstrumentTrumpetWeathered
	InstrumentTrumpetOxidized
	InstrumentZombie
	InstrumentSkeleton
	InstrumentCreeper
	InstrumentDragon
	InstrumentWitherSkeleton
	InstrumentPiglin
)

// NotePlayEvent is a note block about to play: used, hit, or given power. Instrument and Note
// may be changed, Note to at most 24. Cancel it and nothing is heard; a note block used is
// still tuned up a note.
type NotePlayEvent struct {
	Cancellable
	Region     *world.Region
	Pos        cube.Pos
	Instrument Instrument
	// Note is the note set, 0 to 24 (two octaves up from F sharp).
	Note uint8
}

// OnNotePlay listens to note blocks playing.
func OnNotePlay(s *Setup, fn func(e *NotePlayEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.notePlayEv, fn, p, opts...)
}

// CircuitGuard fires the event for a change redstone is about to make on its own: false if a
// listener refused it. The server sets it as the circuits' guard. Runs: owner of the region.
func (s *Host) CircuitGuard(r *world.Region, c *circuit.Change) bool {
	g := s.game
	if g == nil {
		return true
	}
	switch c.Kind {
	case circuit.Extend:
		if g.pistonExtendEv.Has() {
			e := PistonExtendEvent{Region: r, Pos: c.Pos, Facing: c.Facing, Sticky: c.Sticky, Blocks: slices.Clone(c.Moves), Breaks: slices.Clone(c.Breaks)}
			g.pistonExtendEv.fire(&e)
			return !e.Cancelled()
		}
	case circuit.Retract:
		if g.pistonRetractEv.Has() {
			e := PistonRetractEvent{Region: r, Pos: c.Pos, Facing: c.Facing, Sticky: c.Sticky, Blocks: slices.Clone(c.Moves), Breaks: slices.Clone(c.Breaks)}
			g.pistonRetractEv.fire(&e)
			return !e.Cancelled()
		}
	case circuit.Note:
		if g.notePlayEv.Has() {
			e := NotePlayEvent{Region: r, Pos: c.Pos, Instrument: Instrument(c.Instrument), Note: c.Pitch}
			g.notePlayEv.fire(&e)
			c.Instrument, c.Pitch = uint8(e.Instrument), e.Note
			return !e.Cancelled()
		}
	}
	return true
}

// BlockDispenseEvent is a dispenser or dropper given power about to fire one of the item in
// Slot: dropped, put in the container in front, or used as a dispenser uses it (shot, placed,
// poured, worn). Cancel it and the item stays; the block clicks as an empty one does.
type BlockDispenseEvent struct {
	Cancellable
	Region *world.Region
	Pos    cube.Pos
	// Dropper is true for a dropper, which only drops items or puts them in a container.
	Dropper bool
	// Facing is the way it fires.
	Facing cube.Face
	Slot   int
	// Item is the stack in the slot, one of which comes out.
	Item ItemStack
}

// OnBlockDispense listens to dispensers and droppers firing.
func OnBlockDispense(s *Setup, fn func(e *BlockDispenseEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.dispenseEv, fn, p, opts...)
}

// dispenseAllowed fires the BlockDispenseEvent of the dispenser or dropper c at pos firing
// slot towards face: false if a listener refused it. Runs: owner of the region.
func (s *Host) dispenseAllowed(r *world.Region, pos cube.Pos, c *Chest, slot int, face cube.Face) bool {
	if s.game == nil || !s.game.dispenseEv.Has() {
		return true
	}
	e := BlockDispenseEvent{Region: r, Pos: pos, Dropper: c.machine.dropper, Facing: face, Slot: slot, Item: c.items[slot]}
	s.game.dispenseEv.fire(&e)
	return !e.Cancelled()
}
