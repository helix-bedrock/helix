package circuit

import (
	"fmt"
	"maps"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/game/particle"
	"github.com/helix-bedrock/helix/game/weather"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/redstone"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// EntityBoxFunc returns what plates see of an entity: its box, whether it is a mob, and
// false if plates do not see it at all. Runs: owner of the entity's region.
type EntityBoxFunc func(e *world.Entity) (lo, hi mgl32.Vec3, mob, ok bool)

// SetEntityBox sets how plates see entities, at any time. Without it plates stay up.
func (t *Ticker) SetEntityBox(fn EntityBoxFunc) { t.entityBox.set(fn) }

// SetPlateBox sets how plates and buttons see entities where it differs from SetEntityBox, and
// isArrow what presses wood buttons, at any time.
func (t *Ticker) SetPlateBox(fn EntityBoxFunc, isArrow func(e *world.Entity) bool) {
	t.plateBox.set(fn)
	t.isArrow.set(isArrow)
}

// boxOf is what plates and buttons see of an entity.
func (t *Ticker) boxOf(e *world.Entity) (lo, hi mgl32.Vec3, mob, ok bool) {
	if box := t.plateBox.get(); box != nil {
		return box(e)
	}
	if box := t.entityBox.get(); box != nil {
		return box(e)
	}
	return lo, hi, false, false
}

// Push is one move a piston gives an entity.
type Push struct {
	// By is how far it goes, before blocks stop it.
	By mgl32.Vec3
	// Arm is set when the piston's arm pushes it, and clear when a block the piston moves
	// does. Both move only what is pushable by pistons; only an arm's push is passed on.
	Arm bool
	// Launch is set when a moving slime block pushes it, which also throws it that way.
	Launch bool
}

// EntityPushFunc moves an entity a piston runs into. It returns true when an arm pushed
// something that pushes on what is behind it, a falling block. Runs: owner of the entity's
// region.
type EntityPushFunc func(r *world.Region, e *world.Entity, p Push) bool

// SetEntityPush sets how pistons move entities, at any time. Without
// it pistons only change the entity's position.
func (t *Ticker) SetEntityPush(fn EntityPushFunc) { t.entityPush.set(fn) }

// SetPistonBox sets how pistons see entities where it differs from SetEntityBox, at any time.
func (t *Ticker) SetPistonBox(fn EntityBoxFunc) { t.pistonBox.set(fn) }

// MovedShapeFunc returns the box around the shape of a block a piston is moving, in the
// block's own space, and false for one that pushes nothing: no shape, or an open gate.
// Runs: owner of the block's region.
type MovedShapeFunc func(r *world.Region, pos cube.Pos, block uint32) (lo, hi mgl32.Vec3, ok bool)

// SetMovedShape sets the shape pistons push entities with for each moved block, at any
// time. Without it every moved block pushes as a whole block.
func (t *Ticker) SetMovedShape(fn MovedShapeFunc) { t.movedShape.set(fn) }

// GroundFunc sets the on ground state of e if it is a projectile whose box touches lo..hi
// (faces count), as BDS's piston sets its flag: off as the piston starts to retract, so a
// stuck one flies for a tick and hits what it is in; on every tick the piston stays
// extended. Runs: owner of the entity's region.
type GroundFunc func(r *world.Region, e *world.Entity, lo, hi mgl32.Vec3, onGround bool)

// SetGround sets what pistons do to projectiles in their arm's block, at any time. Without
// it they leave projectiles alone.
func (t *Ticker) SetGround(fn GroundFunc) { t.ground.set(fn) }

// observerFace is the way an observer looks.
func observerFace(states map[string]any) redstone.Face {
	v, _ := states[statename.MinecraftFacingDirection].(string)
	face, _ := direction.ParseFace(v)
	return redstone.Face(face) //nolint:gosec // both number the six faces alike
}

// observerHeard has an observer react when the block it looks at changed.
func (t *Ticker) observerHeard(r *world.Region, pos, from cube.Pos, block uint32) {
	states := t.blocks.States(block)
	if from != fromPos(toPos(pos).Side(observerFace(states))) || bitState(states, statename.PoweredBit) {
		return
	}
	if t.circuitOf(r).sys.Component(toPos(pos), redstone.KindPulse) == nil || r.HasScheduledTick(pos, block) {
		return
	}
	r.ScheduleTick(pos, block, t.settings.Get().Observer.Delay, 0)
}

// observerTick turns an observer on or off, on a tick the circuits evaluate next: on
// any other it tries again a tick later.
func (t *Ticker) observerTick(c *regionCircuit, pos cube.Pos, block uint32) {
	if c.sys.SignalTick() {
		c.r.ScheduleTick(pos, block, t.settings.Get().Observer.Retry, 0)
		return
	}
	t.turnObserver(c, pos, block, !bitState(t.blocks.States(block), statename.PoweredBit))
}

// turnObserver sets an observer's state. Turning on gives one pulse and asks for the
// tick that turns it off.
func (t *Ticker) turnObserver(c *regionCircuit, pos cube.Pos, block uint32, on bool) {
	comp := c.sys.Component(toPos(pos), redstone.KindPulse)
	if comp == nil {
		return
	}
	next := t.With(block, statename.PoweredBit, flag(on))
	t.setByCircuit(c, pos, next)
	if !on {
		return
	}
	comp.SetStrength(fullPower)
	if !c.r.HasScheduledTick(pos, next) {
		delay := t.settings.Get().Observer.Delay
		if c.sys.SignalTick() {
			delay++
		}
		c.r.ScheduleTick(pos, next, delay, 0)
	}
}

// The part of a block a pressure plate senses.
const (
	plateInset  = 0.0625
	plateHeight = 0.25
)

// plateSoundHeight is how far up the block a plate clicks.
const plateSoundHeight = 0.1

// plateReach is how far from a plate's block to look for entities touching it.
const plateReach = 1

// plateRule is how a plate reads what stands on it.
type plateRule struct {
	// wait is how long it waits before looking again.
	wait int32
	// weight is the entities at full power of a weighted plate, 0 for one that is
	// simply on.
	weight int32
	// mobs says it ignores anything but mobs.
	mobs bool
}

// plateRuleOf is the rule of the plate called name.
func (t *Ticker) plateRuleOf(name string) plateRule {
	conf := t.settings.Get()
	switch name {
	case blockname.LightWeightedPressurePlate:
		return plateRule{weight: conf.Plate.LightWeight, wait: conf.Plate.WeightedDelay}
	case blockname.HeavyWeightedPressurePlate:
		return plateRule{weight: conf.Plate.HeavyWeight, wait: conf.Plate.WeightedDelay}
	case blockname.StonePressurePlate, blockname.PolishedBlackstonePressurePlate:
		return plateRule{mobs: true, wait: conf.Plate.Delay}
	}
	return plateRule{wait: conf.Plate.Delay}
}

// signalOf is the power a plate gives with this value in its state.
func (p plateRule) signalOf(value int32) int32 {
	if p.weight == 0 {
		return onOff(value == 1)
	}
	return value
}

// valueOf is the state of a plate giving this power.
func (p plateRule) valueOf(power int32) int32 {
	if p.weight == 0 && power > 0 {
		return 1
	}
	return power
}

// plateState is the power the plate in this state gives.
func (t *Ticker) plateState(block uint32) int32 {
	return t.plateRuleOf(t.blocks.Name(block)).signalOf(intState(t.blocks.States(block), statename.RedstoneSignal))
}

// plateSignal is the power a plate should give for what stands on it now.
func (t *Ticker) plateSignal(c *regionCircuit, pos cube.Pos, rule plateRule) int32 {
	if t.entityBox.get() == nil {
		return 0
	}
	x, y, z := float32(pos[0]), float32(pos[1]), float32(pos[2])
	c.found = c.r.AppendEntitiesIn(c.found[:0], x-plateReach, z-plateReach, x+1+plateReach, z+1+plateReach)
	var count int32
	for _, e := range c.found {
		lo, hi, mob, ok := t.boxOf(e)
		if !ok || (rule.mobs && !mob) {
			continue
		}
		if hi[0] > x+plateInset && lo[0] < x+1-plateInset && hi[1] > y && lo[1] < y+plateHeight &&
			hi[2] > z+plateInset && lo[2] < z+1-plateInset {
			count++
		}
	}
	if rule.weight == 0 {
		return onOff(count > 0)
	}
	count = min(count, rule.weight)
	return int32(math.Ceil(float64(count) / float64(rule.weight) * fullPower))
}

// updatePlate sets a plate's state, clicks if it went on or off, and while it gives
// power has it look again later.
func (t *Ticker) updatePlate(c *regionCircuit, pos cube.Pos, block uint32, rule plateRule, old, now int32) {
	next := t.With(block, statename.RedstoneSignal, rule.valueOf(now))
	if next != block && c.r.SetBlock(pos, 0, next) {
		c.r.UpdateNeighbours(pos)
	}
	if (old > 0) != (now > 0) {
		event := packet.SoundEventPressurePlateClickOff
		if now > 0 {
			event = packet.SoundEventPressurePlateClickOn
		}
		c.r.Broadcast(pos, &packet.LevelSoundEvent{
			SoundType: event,
			Position:  mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + plateSoundHeight, float32(pos[2]) + 0.5},
			ExtraData: int32(t.blocks.Hash(next)), //nolint:gosec // hashes are sent as int32
		}, nil)
	}
	if now > 0 {
		c.r.ScheduleTick(pos, next, rule.wait, 0)
	}
}

// plateTick looks again at what stands on a plate, and breaks one with nothing under
// it.
func (t *Ticker) plateTick(c *regionCircuit, pos cube.Pos, block uint32) {
	if !t.attach.DiodeSurvives(c.r, pos) {
		t.fall(c.r, pos, block)
		return
	}
	rule := t.plateRuleOf(t.blocks.Name(block))
	t.updatePlate(c, pos, block, rule, t.plateState(block), t.plateSignal(c, pos, rule))
}

// stepOn is what an entity touching a plate does. A plate that was up goes down at
// once; a weighted one that is down changes its strength, and comes up only on its
// tick.
func (t *Ticker) stepOn(c *regionCircuit, pos cube.Pos, block uint32) {
	rule := t.plateRuleOf(t.blocks.Name(block))
	old := t.plateState(block)
	now := t.plateSignal(c, pos, rule)
	switch {
	case now <= 0 || now == old:
	case old == 0:
		c.r.CancelTick(pos, block)
		t.updatePlate(c, pos, block, rule, old, now)
	default:
		if c.r.SetBlock(pos, 0, t.With(block, statename.RedstoneSignal, rule.valueOf(now))) {
			c.r.UpdateNeighbours(pos)
		}
	}
}

// entitiesOnPlates finds the plates and tripwires entities touch. Runs: owner of the region.
func (t *Ticker) entitiesOnPlates(c *regionCircuit) {
	if t.entityBox.get() == nil {
		return
	}
	c.moving = c.r.AppendEntities(c.moving[:0])
	var cc world.ChunkCache
	for _, e := range c.moving {
		lo, hi, _, ok := t.boxOf(e)
		if !ok {
			continue
		}
		for x := floor(lo[0]); x <= floor(hi[0]); x++ {
			for z := floor(lo[2]); z <= floor(hi[2]); z++ {
				for y := floor(lo[1]); y <= floor(hi[1]); y++ {
					pos := cube.Pos{x, y, z}
					b, ok := c.r.CachedBlock(&cc, pos, 0)
					if !ok {
						continue
					}
					switch t.kind(b) {
					case kindPlate:
						t.stepOn(c, pos, b)
					case kindButton:
						t.arrowHitsButton(c, e, pos, b)
					case kindTripWire:
						if !bitState(t.blocks.States(b), statename.PoweredBit) {
							t.wireUpdate(c, pos, b)
						}
					}
				}
			}
		}
	}
}

// floor is the block coordinate of v.
func floor(v float32) int { return int(math.Floor(float64(v))) }

// SetJukeboxPower gives a jukebox the power of what it is doing. Runs: owner of the region.
func (t *Ticker) SetJukeboxPower(r *world.Region, pos cube.Pos, power int32) {
	if comp := t.circuitOf(r).sys.Component(toPos(pos), redstone.KindProducer); comp != nil {
		comp.SetStrength(power)
	}
}

// SetChestViewers gives a trapped chest the power of its n viewers. Runs: owner of the
// region.
func (t *Ticker) SetChestViewers(r *world.Region, pos cube.Pos, n int32) {
	if comp := t.circuitOf(r).sys.Component(toPos(pos), redstone.KindProducer); comp != nil {
		comp.SetStrength(min(n, fullPower))
	}
}

// SetShulkerOpen is a player opening (open) or closing the shulker box at pos. As in BDS,
// each open takes the box out of the circuit and each close puts it back at once, before
// the lid shuts: while it is out, nothing stands on the corner past it, so wire steps up
// or down past an open box as it would past air. Runs: owner of the region.
func (t *Ticker) SetShulkerOpen(r *world.Region, pos cube.Pos, open bool) {
	block, ok := r.Block(pos, 0)
	if !ok || t.kind(block) != kindShulker {
		return
	}
	c, p := t.circuitOf(r), toPos(pos)
	if open {
		c.sys.Remove(p)
	} else {
		shulkerConsumer(c, p)
	}
	c.sys.Invalidate(p)
}

// shulkerConsumer makes the shulker box at p what BDS has while it is shut, measured on a
// running BDS 1.26.70: a consumer set as the lamp is, which power does nothing to. A box
// already in the circuit keeps its component.
func shulkerConsumer(c *regionCircuit, p redstone.Pos) {
	if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
		comp.SetSideInput(true)
		comp.SetFromCapacitor(false)
	}
}

// BDS's names in a note block's block entity.
const (
	noteTag = "note"
)

// BDS's numbers for a note block.
const (
	noteCount = 25
	// noteMaxPitched is the last instrument that plays the note set; the heads above it
	// play noteFixed and show no particle.
	noteMaxPitched = 19
	noteFixed      = 9
)

// noteParticleHeight is how far up the block a note block's particle shows.
const noteParticleHeight = 1.2

// instrumentNone says a block lets no note block play under it.
const instrumentNone = 0xff

// loadInstruments fills what each state plays above and below a note block.
func (t *Ticker) loadInstruments(n int) error {
	table, err := data.NoteInstrumentData()
	if err != nil {
		return fmt.Errorf("note instruments: %w", err)
	}
	t.noteAbove, t.noteBelow = make([]uint8, n), make([]uint8, n)
	for id := range uint32(n) { //nolint:gosec // states fit
		name := t.blocks.Name(id)
		t.noteBelow[id] = table.Below[name]
		t.noteAbove[id] = instrumentNone
		if v, ok := table.Above[name]; ok {
			t.noteAbove[id] = v
		}
	}
	return nil
}

// instrument is what the note block at pos plays: what is above it, or with air there
// what is below it. False if it plays nothing.
func (t *Ticker) instrument(r *world.Region, pos cube.Pos) (uint8, bool) {
	above, ok := r.Block(cube.Pos{pos[0], pos[1] + 1, pos[2]}, 0)
	if !ok {
		return 0, false
	}
	if above != t.blocks.Air() {
		if int(above) >= len(t.noteAbove) || t.noteAbove[above] == instrumentNone {
			return 0, false
		}
		return t.noteAbove[above], true
	}
	below, ok := r.Block(cube.Pos{pos[0], pos[1] - 1, pos[2]}, 0)
	if !ok || int(below) >= len(t.noteBelow) {
		return 0, ok
	}
	return t.noteBelow[below], true
}

// noteEntity is a note block's block entity: the note it is set to, and whether it
// has power, so it only plays as power comes.
type noteEntity struct {
	saved   map[string]any
	note    uint8
	powered bool
}

// SaveData is what BDS saves of a note block.
func (e *noteEntity) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(e.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = nbtkey.BlockEntityMusic
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	m[noteTag] = e.note
	return m
}

// NetworkData is the same: BDS sends it as it saves it.
func (e *noteEntity) NetworkData(pos cube.Pos) map[string]any { return e.SaveData(pos) }

// loadNote brings back a note block's block entity.
func loadNote(saved map[string]any) *noteEntity {
	note, _ := saved[noteTag].(uint8)
	kept := maps.Clone(saved)
	delete(kept, noteTag)
	return &noteEntity{saved: kept, note: note}
}

// ensureNote returns the block entity of the note block at pos, making one if the
// world holds none.
func (t *Ticker) ensureNote(r *world.Region, pos cube.Pos) *noteEntity {
	if be, ok := r.BlockEntity(pos); ok {
		if e, ok := be.(*noteEntity); ok {
			return e
		}
	}
	e := &noteEntity{}
	r.SetBlockEntity(pos, e)
	return e
}

// playNote sends what BDS sends for a note: the block event, the sound and the
// particle. It sends no particle colour, whose format was not read. The guard is asked
// first, and may change the instrument and the note.
func (t *Ticker) playNote(r *world.Region, pos cube.Pos, note uint8) {
	instrument, ok := t.instrument(r, pos)
	if !ok {
		return
	}
	c := Change{Kind: Note, Pos: pos, Instrument: instrument, Pitch: note}
	if !t.allowed(r, &c) {
		return
	}
	instrument, note = c.Instrument, min(c.Pitch, noteCount-1)
	r.Broadcast(pos, &packet.BlockEvent{
		Position:  protocol.BlockPos{int32(pos[0]), int32(pos[1]), int32(pos[2])}, //nolint:gosec // block coordinates fit int32
		EventType: int32(instrument), EventData: int32(note),
	}, nil)
	r.PostGameEvent(world.GameEvent{ID: int32(gameevent.NoteBlockPlay), Pos: mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + 0.5, float32(pos[2]) + 0.5}})
	pitch := int32(note)
	if instrument > noteMaxPitched {
		pitch = noteFixed
	}
	r.Broadcast(pos, &packet.LevelSoundEvent{
		SoundType: packet.SoundEventNote,
		Position:  mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])},
		ExtraData: int32(instrument)<<8 | pitch,
	}, nil)
	if instrument <= noteMaxPitched {
		r.SpawnParticle(particle.Note, mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + noteParticleHeight, float32(pos[2]) + 0.5})
	}
}

// nameTNT is the block redstone lights.
const nameTNT = "minecraft:tnt"

// SetPowerDripleaf sets what power reaching a big dripleaf does (as in BDS: a tilted
// head goes back up). Call it before the world ticks.
func (t *Ticker) SetPowerDripleaf(fn func(r *world.Region, pos cube.Pos)) { t.powerDripleaf = fn }

// Powered reports whether the circuit part at pos has power. Runs: owner of the region.
func (t *Ticker) Powered(r *world.Region, pos cube.Pos) bool { return t.Signal(r, pos) > 0 }

// SetPowerStructure sets what power reaching (on) or leaving (off) a structure block does.
// Call it before the world ticks.
func (t *Ticker) SetPowerStructure(fn func(r *world.Region, pos cube.Pos, on bool)) {
	t.powerStructure = fn
}

// SetCommandBlocks sets what power reaching (on) or leaving (off) a command block does and
// what its scheduled tick does: the circuit only reports power and passes the tick on, the
// block entity decides. Call it before the world ticks.
func (t *Ticker) SetCommandBlocks(power func(r *world.Region, pos cube.Pos, on bool), tick func(r *world.Region, pos cube.Pos, block uint32)) {
	t.powerCommand, t.tickCommand = power, tick
}

// SetPowerTNT sets what power reaching a TNT block does. Call it before the world ticks.
func (t *Ticker) SetPowerTNT(fn func(r *world.Region, pos cube.Pos)) { t.powerTNT = fn }

// notePower plays a note block as power comes to it.
func (t *Ticker) notePower(r *world.Region, pos cube.Pos, on bool) {
	e := t.ensureNote(r, pos)
	if e.powered == on {
		return
	}
	e.powered = on
	if on {
		t.playNote(r, pos, e.note)
	}
}

// UseBlock is a player using a block the circuits answer for: a note block goes up a
// note and plays, a daylight sensor swaps with its inverted form. False if it is
// neither. Runs: owner of the region.
func (t *Ticker) UseBlock(r *world.Region, pos cube.Pos, block uint32) bool {
	switch t.kind(block) {
	case kindNote:
		e := t.ensureNote(r, pos)
		e.note = (e.note + 1) % noteCount
		r.SaveBlockEntity(pos)
		t.playNote(r, pos, e.note)
		return true
	case kindDaylight:
		next := choose(t.blocks.Name(block) == blockname.DaylightDetector, blockname.DaylightDetectorInverted, blockname.DaylightDetector)
		if r.SetBlock(pos, 0, t.named(next, block)) {
			r.UpdateNeighbours(pos)
		}
		return true
	}
	return false
}

// AttackBlock is a player starting to break a block: a note block plays. Runs: owner
// of the region.
func (t *Ticker) AttackBlock(r *world.Region, pos cube.Pos, block uint32) {
	if t.kind(block) == kindNote {
		t.playNote(r, pos, t.ensureNote(r, pos).note)
	}
}

// RedstoneTick reports whether this is the tick after the circuits of r evaluated, the
// only tick BDS's piston, bell, lectern and hopper ticks act on (their check that the
// circuit counter has reached the interval). Runs: owner of the region.
func (t *Ticker) RedstoneTick(r *world.Region) bool {
	return !t.circuitOf(r).sys.SignalTick()
}

// Signal is the strength of the circuit part at pos, -1 when there is none, as BDS's
// armour stand reads its block's component. Runs: owner of the region.
func (t *Ticker) Signal(r *world.Region, pos cube.Pos) int32 {
	return int32(t.circuitOf(r).sys.Strength(toPos(pos)))
}

// PowerAt is the power of the redstone at pos and around it, 0 to 15, as BDS works it out for an
// entity there. Runs: any core, read only, while the circuits do not run.
func (t *Ticker) PowerAt(r *world.Region, pos cube.Pos) int32 {
	v, _ := r.LocalSet(localKey{})
	if c, ok := v.(*regionCircuit); ok {
		return c.sys.PowerAt(toPos(pos))
	}
	return 0
}

// IsComponent reports whether the block state is one redstone deals with: wire, torches,
// repeaters, comparators, sources such as levers, buttons and plates, and the blocks power
// works on such as lamps, pistons, doors, rails and note blocks. Runs: anywhere.
func (t *Ticker) IsComponent(block uint32) bool { return t.isRedstone(block) }

// daylightInterval is how often in clock ticks a sensor reads the sky.
const daylightInterval = 20

// SetClock sets the clock daylight sensors read. Call it before any player joins. Without one
// they give no power.
func (t *Ticker) SetClock(c *daytime.Clock) { t.clock = c }

// SetWeather sets the weather that dims what daylight sensors read. Call it before any player
// joins.
func (t *Ticker) SetWeather(w *weather.Weather) { t.weather = w }

// daylightEntity is a daylight sensor's block entity: what makes it read the sky.
type daylightEntity struct {
	t     *Ticker
	saved map[string]any
}

// ensureDaylight gives the sensor at pos its block entity if the world holds none.
func (t *Ticker) ensureDaylight(r *world.Region, pos cube.Pos) {
	if be, ok := r.BlockEntity(pos); ok {
		if _, ok := be.(*daylightEntity); ok {
			return
		}
	}
	r.SetBlockEntity(pos, &daylightEntity{t: t})
}

// SaveData is BDS's compound for it.
func (e *daylightEntity) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(e.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = nbtkey.BlockEntityDaylightDetector
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	return m
}

// NetworkData is the same: nothing in it is hidden.
func (e *daylightEntity) NetworkData(pos cube.Pos) map[string]any { return e.SaveData(pos) }

// TickBlockEntity reads the sky on every twentieth tick of the clock, as BDS's block actor.
func (e *daylightEntity) TickBlockEntity(r *world.Region, pos cube.Pos) {
	t := e.t
	if t.clock == nil || t.clock.Time()%daylightInterval != 0 {
		return
	}
	block, ok := r.Block(pos, 0)
	if !ok || t.kind(block) != kindDaylight {
		return
	}
	time, cycle := t.clock.Time(), t.clock.Cycle()
	power := daytime.SensorSignal(r.SkyLight(pos), daytime.SunAngle(time, cycle), daytime.SkyDarken(time, cycle, t.weather.Rain(), t.weather.Thunder()), t.blocks.Name(block) == blockname.DaylightDetectorInverted)
	if next := t.With(block, statename.RedstoneSignal, power); next != block && r.SetBlock(pos, 0, next) {
		r.UpdateNeighbours(pos)
	}
	if comp := t.circuitOf(r).sys.Component(toPos(pos), redstone.KindProducer); comp != nil {
		comp.SetStrength(power)
	}
}
