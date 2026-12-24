// Package circuit connects vanilla's redstone blocks to the redstone library, as
// BDS 1.26.60's blocks do: which component each block makes, and what it does when
// its power changes. Each region has a System of its own; regions that merge or
// split move their components with their chunks, so nothing a player sees changes.
//
// API: advanced (redstone behaviour follows Minecraft versions).
package circuit

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/weather"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/redstone"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

const (
	kindNone kind = iota
	kindWire
	kindTorch
	kindBlock
	kindLamp
	kindRepeater
	kindComparator
	kindLever
	kindButton
	kindDoor
	kindTrapdoor
	kindGate
	kindPiston
	kindHopper
	kindDispenser
	kindObserver
	kindPlate
	kindNote
	kindTarget
	kindTrapped
	// kindDripleaf is a big dripleaf, which power keeps level.
	kindDripleaf
	kindDaylight
	kindHook
	kindTripWire
	kindTNT
	// kindStructure is a structure block, which runs its mode when power reaches it.
	kindStructure
	// kindCommand is an impulse, repeating or chain command block: power schedules its run.
	kindCommand
	kindPoweredRail
	kindPlainRail
	kindDetectorRail
	kindJukebox
	kindBell
	kindShelf
	kindRod
	kindLectern
	kindSculk
	kindShrieker
	// kindShulker is a shulker box of any colour: a consumer that does nothing with power, so
	// the box acts in the circuit as a solid block that conducts, as BDS.
	kindShulker
	// kindCatalyst is a sculk catalyst: no power, only its queued tick ending its bloom.
	kindCatalyst
	// kindHead is a mob head or skull: a consumer that takes a torch's half pulse, whose
	// strength a dragon or piglin head's block entity reads to move its mouth.
	kindHead
	// kindBulb is a copper bulb of any oxidation, waxed or not: power changes queue a tick
	// one game tick later, which sets powered_bit and flips lit on a rising edge.
	kindBulb
)

// FallFunc removes a block that lost what held it and throws out its drops.
type FallFunc func(r *world.Region, pos cube.Pos, block uint32)

// DispenseFunc fires a dispenser or dropper.
type DispenseFunc func(r *world.Region, pos cube.Pos, block uint32)

// Ticker gives a world its circuits and hands every other block matter to the
// BlockTicker it embeds.
type Ticker struct {
	world.BlockTicker
	// settings are the numbers in use.
	settings *Settings
	blocks   *registry.Blocks
	items    *registry.Items
	attach   *attach.Table
	// pistons is what pistons do with each block, moving the moving block's state.
	pistons pistonRules
	moving  uint32
	// wireStates holds, for each block state, the state wireState gives for each of
	// its 81 sets of connections, filled the first time the state is asked about.
	wireStates []atomic.Pointer[[WireCombos]uint32]
	// withs holds, for each block state, the answers with gave for it so far.
	withs []atomic.Pointer[[]withEntry]
	// dispense fires dispensers and droppers. Set before any player joins.
	dispense DispenseFunc
	// sculk is what the player package does for sculk blocks.
	sculk SculkHooks
	fall  FallFunc
	// These are by block state. They are made once and only read, as regions tick
	// in parallel.
	power []redstone.Power
	kinds []kind
	// joins is how wire connects to a state, stops whether a state is a conductor
	// that is no signal source, which keeps wire from stepping past it.
	joins []join
	stops []bool
	// reads is whether a comparator reads the block past a state.
	reads []bool
	// arms is whether a state is a piston's arm (normal or sticky).
	arms []bool
	// signals is what a comparator reads from a state.
	signals []signal
	// noteAbove and noteBelow are what each state plays on and under a note block.
	noteAbove, noteBelow []uint8
	// entityBox is how plates see entities.
	entityBox hook[EntityBoxFunc]
	// bellHeard is who is told of a bell that warns.
	bellHeard hook[BellHeardFunc]
	cartBox   hook[CartBoxFunc]
	// plateBox is how plates and buttons see entities, if it differs from entityBox. isArrow
	// picks out what presses wood buttons.
	plateBox hook[EntityBoxFunc]
	isArrow  hook[func(e *world.Entity) bool]
	// clock is what daylight sensors read. Set before any player joins.
	clock *daytime.Clock
	// weather dims the sky daylight sensors read. Set before any player joins.
	weather *weather.Weather
	// entityPush is how pistons move entities.
	entityPush hook[EntityPushFunc]
	// pistonBox is how pistons see entities, if it differs from entityBox.
	pistonBox hook[EntityBoxFunc]
	// movedShape is the shape a moved block pushes entities with.
	movedShape hook[MovedShapeFunc]
	// ground sets projectiles in a piston arm's block on or off the ground.
	ground hook[GroundFunc]
	// powerTNT is what power reaching a TNT block does.
	powerTNT func(r *world.Region, pos cube.Pos)
	// powerStructure is what power reaching or leaving a structure block does; on says which.
	powerStructure func(r *world.Region, pos cube.Pos, on bool)
	// powerCommand is what power reaching (on) or leaving (off) a command block does.
	powerCommand func(r *world.Region, pos cube.Pos, on bool)
	// tickCommand is a command block's scheduled tick, where its command runs.
	tickCommand func(r *world.Region, pos cube.Pos, block uint32)
	// powerDripleaf is what power reaching a big dripleaf does.
	powerDripleaf func(r *world.Region, pos cube.Pos)
	// achieve is what the moments that earn achievements run.
	achieve AchievementHooks
	// guard allows or refuses the changes the circuits make on their own; none allows all.
	guard hook[GuardFunc]
	// far are the farDims by dimension, parked what the circuits of unloaded chunks remember
	// (far.go).
	far    sync.Map
	parked parking
}

// localKey finds a region's circuit state on it.
type localKey struct{}

// regionCircuit is one region's System and what it asks of the region.
type regionCircuit struct {
	t      *Ticker
	r      *world.Region
	sys    *redstone.System
	seeded bool
	// conf is the Config sys was last given.
	conf *Config
	// recheck asks for paths stopped at chunks a merge brought in to be tried again.
	recheck bool
	// moving and found are kept to look for entities without allocating, emptied every tick
	// (forgetEntities).
	moving, found []*world.Entity
	// run is r.Parallel, made once: separate circuits evaluate on idle cores in a crowded
	// region, with the same result as one after another.
	run redstone.Runner
	// links is Links' scratch.
	links linkScratch
	// recordUntil is the region tick up to which the change record stays on (record.go);
	// recordTick the region tick of the last recorded evaluation.
	recordUntil, recordTick int64
	// far is the dimension's farDim; unloads is Region.Unloads as parkUnloaded last ran.
	far     *farDim
	unloads uint64
	// restoring are the states the chunk being seeded gets back, by position.
	restoring map[redstone.Pos]redstone.State
}

// NewTicker returns a Ticker with BDS's conductivity.
func NewTicker(reg *registry.Registry, attached *attach.Table, fall FallFunc, next world.BlockTicker) (*Ticker, error) {
	blocks := reg.Blocks
	table, err := data.RedstoneConductivity()
	if err != nil {
		return nil, fmt.Errorf("circuit: %w", err)
	}
	t := &Ticker{settings: NewSettings(DefaultConfig()), BlockTicker: next, blocks: blocks, items: reg.Items, attach: attached, fall: fall}
	t.wireStates = make([]atomic.Pointer[[WireCombos]uint32], blocks.Count())
	t.withs = make([]atomic.Pointer[[]withEntry], blocks.Count())
	if t.pistons, err = loadPistonRules(); err != nil {
		return nil, fmt.Errorf("circuit: %w", err)
	}
	if id, ok := blocks.Block(blockname.MovingBlock); ok {
		t.moving = id
	}
	n := blocks.Count()
	if err := t.loadInstruments(n); err != nil {
		return nil, fmt.Errorf("circuit: %w", err)
	}
	t.power, t.kinds, t.stops = make([]redstone.Power, n), make([]kind, n), make([]bool, n)
	t.joins, t.signals = make([]join, n), make([]signal, n)
	flags, err := data.AllBlockTypeFlags()
	if err != nil {
		return nil, fmt.Errorf("circuit: %w", err)
	}
	t.reads, t.arms = make([]bool, n), make([]bool, n)
	for id := range uint32(n) { //nolint:gosec // states fit
		name := blocks.Name(id)
		k := kindOf(blocks, id)
		t.kinds[id] = k
		t.joins[id] = joinOf(k)
		t.signals[id] = signalOf(name, k)
		t.reads[id] = readsThrough(flags[name]) && !signalSource(k)
		t.arms[id] = name == blockname.PistonArmCollision || name == blockname.StickyPistonArmCollision
		answer := table[name].Power
		if c := table[name]; c.State != "" {
			answer = c.Values[fmt.Sprint(blocks.States(id)[c.State])]
		}
		switch answer {
		case data.Conductor:
			t.power[id], t.stops[id] = redstone.PowerConductor, !signalSource(k)
		case data.Insulator:
			t.power[id] = redstone.PowerInsulator
		}
	}
	return t, nil
}

// SetSettings shares the numbers in use with whoever holds s. Call it before any player
// joins.
func (t *Ticker) SetSettings(s *Settings) { t.settings = s }

// SetDispense sets what fires dispensers and droppers. Call it before any player
// joins.
func (t *Ticker) SetDispense(fn DispenseFunc) { t.dispense = fn }

// kind returns the class of a state.
func (t *Ticker) kind(block uint32) kind {
	if int(block) < len(t.kinds) {
		return t.kinds[block]
	}
	return kindNone
}

// circuitOf returns r's circuit state. Runs: owner of the region.
func (t *Ticker) circuitOf(r *world.Region) *regionCircuit {
	v := r.Local(localKey{}, func() any {
		return &regionCircuit{t: t, r: r, sys: redstone.New(), run: r.Parallel, far: t.farOf(r.Dimension())}
	})
	c, _ := v.(*regionCircuit)
	return c
}

// AfterEntities seeds a new System, applies queued changes and, every redstone
// tick, evaluates: after the chunks and entities ticked, as BDS. Block entities read
// what it worked out on the next tick. Runs: owner of the region.
func (t *Ticker) AfterEntities(r *world.Region) {
	c := t.circuitOf(r)
	if !c.seeded {
		c.seeded = true
		r.EachChunk(func(pos mcdb.ChunkPos) { t.seedChunk(c, pos) })
	}
	if n := r.Unloads(); n != c.unloads {
		c.unloads = n
		t.parkUnloaded(c)
	}
	c.far.step(r.Dimension(), r.CurrentTick())
	if c.recheck {
		c.recheck = false
		c.sys.RecheckWaiting(c)
	}
	if conf := t.settings.Get(); conf != c.conf {
		c.conf = conf
		c.sys.Interval = conf.Interval
		c.sys.SetRules(conf.Rules)
	}
	t.entitiesOnPlates(c)
	c.sys.UpdateDependencies(c)
	evaluate := c.sys.Tick()
	c.recordStep(evaluate)
	if evaluate {
		c.sys.EvaluateParallel(c, c.run)
	}
	c.forgetEntities()
}

// forgetEntities empties the lists the tick looked for entities with: one that left with its
// chunk would stay in memory, and all it knows with it, for as long as they name it.
func (c *regionCircuit) forgetEntities() {
	clear(c.moving[:cap(c.moving)])
	clear(c.found[:cap(c.found)])
}

// RegionsMerged moves src's circuits into dst. A region that never ticked has
// nothing to move: its chunks are seeded with dst's next tick.
func (t *Ticker) RegionsMerged(dst, src *world.Region) {
	d, s := t.circuitOf(dst), t.circuitOf(src)
	d.sys.Merge(s.sys)
	d.seeded = d.seeded && s.seeded
	d.recheck = true
	// Whatever left src since its last tick is still to be parked.
	d.unloads = ^uint64(0)
}

// RegionSplit moves the circuits of the chunks that left r to n.
func (t *Ticker) RegionSplit(r, n *world.Region, in func(pos mcdb.ChunkPos) bool) {
	from, to := t.circuitOf(r), t.circuitOf(n)
	from.sys.SplitOff(to.sys, func(origin redstone.Pos) bool {
		return in(mcdb.ChunkPos{origin.X >> 4, origin.Z >> 4})
	})
	to.seeded = from.seeded
	from.unloads, to.unloads = ^uint64(0), ^uint64(0)
}

// ChunkTicked tells the blocks of a chunk what changed. Runs: owner of the region.
func (t *Ticker) ChunkTicked(r *world.Region, pos mcdb.ChunkPos) {
	c := t.circuitOf(r)
	c.sys.UpdateChunk(redstone.Pos{X: pos[0] << 4, Z: pos[1] << 4}, c)
}

// ChunkArrived makes the components of a chunk that just loaded. Runs: owner of
// the region.
func (t *Ticker) ChunkArrived(r *world.Region, pos mcdb.ChunkPos) {
	c := t.circuitOf(r)
	if !c.seeded {
		return
	}
	t.seedChunk(c, pos)
	c.sys.ChunkLoaded(redstone.Pos{X: pos[0] << 4, Z: pos[1] << 4})
}

// isRedstone reports whether a state is a block with a component.
func (t *Ticker) isRedstone(block uint32) bool { return t.kind(block) != kindNone }

// seedChunk makes a component for each redstone block in a chunk. Those the graph or the
// parking (far.go) still knows come first, in the order they had, and go on where they stopped.
func (t *Ticker) seedChunk(c *regionCircuit, pos mcdb.ChunkPos) {
	t.markChunk(c, pos)
	states := c.sys.ChunkStates(redstone.Pos{X: pos[0] << 4, Z: pos[1] << 4}, nil)
	if parked := t.parked.take(parkedKey{c.r.Dimension(), pos}); len(states) == 0 {
		states = parked
	}
	if len(states) > 0 {
		c.restoring = make(map[redstone.Pos]redstone.State, len(states))
		for _, s := range states {
			c.restoring[s.Pos] = s
		}
		for _, s := range states {
			p := fromPos(s.Pos)
			if block, ok := c.r.Block(p, 0); ok && t.isRedstone(block) {
				t.setup(c, p, block, true)
				if comp := c.sys.At(s.Pos); comp != nil {
					comp.Restore(s)
				}
			}
		}
	}
	c.r.FindBlocks(pos, t.isRedstone, func(p cube.Pos, block uint32) {
		if _, ok := c.restoring[toPos(p)]; !ok {
			t.setup(c, p, block, true)
		}
		t.reachAcross(c, p, block)
	})
	c.restoring = nil
}

// reachAcross loads the chunk beside pos, unticked (Region.Reach), when the block there carries
// a signal on along a line and stands on its chunk's border: BDS has the whole view loaded, so
// a redstone line, powered rails or a trip wire running on past the chunks Helix holds still
// work there. Loaded when the line's own chunk loads, before a pulse comes along it.
// Beside a chunk whose circuit may run on its own it is held with that one (far.go).
func (t *Ticker) reachAcross(c *regionCircuit, pos cube.Pos, block uint32) {
	if !t.isLine(block) {
		return
	}
	x, z := pos[0]&15, pos[2]&15
	if x > 0 && x < 15 && z > 0 && z < 15 {
		return
	}
	cx, cz := int32(pos[0]>>4), int32(pos[2]>>4) //nolint:gosec // block X and Z fit int32 chunks
	marked := c.far.marked(mcdb.ChunkPos{cx, cz})
	reach := func(to mcdb.ChunkPos) {
		c.r.Reach(to)
		if marked {
			c.far.mark(to)
		}
	}
	switch x {
	case 0:
		reach(mcdb.ChunkPos{cx - 1, cz})
	case 15:
		reach(mcdb.ChunkPos{cx + 1, cz})
	}
	switch z {
	case 0:
		reach(mcdb.ChunkPos{cx, cz - 1})
	case 15:
		reach(mcdb.ChunkPos{cx, cz + 1})
	}
}

// Placed keeps the circuit in step with a block change, unless the circuit made
// it. A new block replaces the component of the old one and changes the paths
// through its position.
func (t *Ticker) Placed(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	t.BlockTicker.Placed(r, pos, block, layer)
	if layer != 0 {
		return
	}
	c := t.circuitOf(r)
	if c.sys.Locked() {
		return
	}
	p := toPos(pos)
	k := t.kind(block)
	old := c.sys.At(p)
	wasWire := old != nil && old.Kind() == redstone.KindWire
	if old != nil && (k == kindNone || old.Kind() != componentKind(k)) {
		c.sys.Remove(p)
	}
	if k != kindNone {
		t.setup(c, pos, block, false)
		if at := (mcdb.ChunkPos{p.X >> 4, p.Z >> 4}); t.isCapacitor(block) && c.far.mark(at) {
			t.markAcross(c, at)
		} else {
			t.reachAcross(c, pos, block)
		}
	}
	// A rail joins the rails beside it before the paths here are told: BDS takes the
	// components of those rails out as it sets them, and what is on its way out is not asked
	// for its sources.
	if isRailKind(k) {
		// As BDS: a rail set down checks its support first, with the shape it came with, so one
		// a piston leaves over a gap drops a tick later.
		if !t.railSurvives(r, pos, block) {
			r.ScheduleTick(pos, block, 1, 0)
		}
		t.railPlaced(c, pos)
	}
	c.sys.Invalidate(p)
	switch {
	case k == kindHopper && old == nil:
		t.hopperChanged(r, pos)
	case k == kindHook:
		t.hookLook(c, pos, block, hookNoSource)
		if !t.hookHeld(r, pos, block) {
			r.ScheduleTick(pos, block, 1, 0)
		}
	case k == kindTripWire:
		t.tellHooks(c, pos)
	case k == kindWire:
		t.refreshWire(c, pos)
		t.tickWireAround(c, pos, false)
	case wasWire:
		t.tickWireAround(c, pos, true)
	}
}

// NeighbourChanged lets a burnt out torch try again, has wire look at its
// connections and whatever lost its support fall, each a tick later as BDS does.
func (t *Ticker) NeighbourChanged(r *world.Region, pos, from cube.Pos, block uint32, layer uint8) {
	if layer == 0 {
		switch t.kind(block) {
		case kindTorch:
			if comp := t.circuitOf(r).sys.Component(toPos(pos), redstone.KindTorch); comp != nil {
				comp.ResetBurnOut()
			}
		case kindWire:
			if !t.attach.WireSurvives(r, pos) || t.wireState(r, pos, block) != block {
				r.ScheduleTick(pos, block, 1, 0)
			}
		case kindRepeater, kindComparator:
			if !t.attach.DiodeSurvives(r, pos) {
				r.ScheduleTick(pos, block, 1, 0)
			}
		case kindPiston:
			t.armNeighbour(r, pos, block)
		case kindPoweredRail, kindPlainRail, kindDetectorRail:
			if !t.railSurvives(r, pos, block) {
				r.ScheduleTick(pos, block, 1, 0)
			}
		case kindObserver:
			t.observerHeard(r, pos, from, block)
		case kindButton:
			if !t.attach.ButtonHeld(r, pos, block) {
				r.ScheduleTick(pos, block, 1, 0)
			}
		case kindLever:
			// LeverBlock's neighborChanged looks only when its holder changed.
			if from == t.attach.LeverHolder(pos, block) && !t.attach.LeverHeld(r, pos, block) {
				r.ScheduleTick(pos, block, 1, 0)
			}
		case kindPlate:
			if !t.attach.DiodeSurvives(r, pos) {
				r.ScheduleTick(pos, block, 1, 0)
			}
		case kindHook:
			if !t.hookHeld(r, pos, block) {
				r.ScheduleTick(pos, block, 1, 0)
			}
		case kindBell:
			t.bellNeighbour(r, pos, from, block)
		case kindHopper:
			t.hopperChanged(r, pos)
		default:
			if t.IsArm(block) {
				t.armNeighbour(r, pos, block)
			}
		}
	}
	t.BlockTicker.NeighbourChanged(r, pos, from, block, layer)
}

// QueuedTick breaks wire, a repeater or a comparator that lost its support, joins
// wire up, and turns a lit lamp with no power off.
func (t *Ticker) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
	switch t.kind(block) {
	case kindWire:
		if !t.attach.WireSurvives(r, pos) {
			t.fall(r, pos, block)
			return
		}
		t.refreshWire(t.circuitOf(r), pos)
	case kindRepeater, kindComparator:
		if !t.attach.DiodeSurvives(r, pos) {
			t.fall(r, pos, block)
		}
	case kindBulb:
		t.bulbTick(t.circuitOf(r), pos, block)
	case kindLamp:
		c := t.circuitOf(r)
		if t.blocks.Name(block) == blockname.LitRedstoneLamp && c.sys.Strength(toPos(pos)) == 0 {
			t.setByCircuit(c, pos, t.named(blockname.RedstoneLamp, block))
		}
	case kindDispenser:
		if t.dispense != nil {
			t.dispense(r, pos, block)
		}
	case kindPoweredRail, kindPlainRail, kindDetectorRail:
		if !t.railSurvives(r, pos, block) {
			t.fall(r, pos, block)
			return
		}
		if t.kind(block) == kindDetectorRail && bitState(t.blocks.States(block), statename.RailDataBit) {
			t.detectorCheck(t.circuitOf(r), pos, block)
		}
	case kindObserver:
		t.observerTick(t.circuitOf(r), pos, block)
	case kindTarget:
		t.targetTick(r, pos)
	case kindButton:
		t.buttonTick(r, pos, block)
	case kindLever:
		if now, ok := r.Block(pos, 0); ok && now == block && !t.attach.LeverHeld(r, pos, block) {
			t.fall(r, pos, block)
			return
		}
	case kindPlate:
		t.plateTick(t.circuitOf(r), pos, block)
	case kindHook:
		t.hookTick(t.circuitOf(r), pos, block)
	case kindBell:
		if !t.bellHeld(r, pos, block) {
			t.fall(r, pos, block)
		}
	case kindTripWire:
		if bitState(t.blocks.States(block), statename.PoweredBit) {
			t.wireUpdate(t.circuitOf(r), pos, block)
		}
	case kindRod:
		t.rodTick(r, pos, block)
	case kindLectern:
		t.lecternTick(t.circuitOf(r), pos, block)
	case kindSculk:
		t.sculkTick(r, pos, block)
	case kindShrieker:
		t.shriekerTick(r, pos, block)
	case kindCatalyst:
		t.catalystTick(r, pos, block)
	case kindCommand:
		if t.tickCommand != nil {
			t.tickCommand(r, pos, block)
		}
	default:
		t.BlockTicker.QueuedTick(r, pos, block)
	}
}

// setup makes the component of block at pos, or brings an existing one up to date
// with the block's state. load says the block came with its chunk rather than
// being placed.
func (t *Ticker) setup(c *regionCircuit, pos cube.Pos, block uint32, load bool) {
	p := toPos(pos)
	name := t.blocks.Name(block)
	states := t.blocks.States(block)
	switch t.kind(block) {
	case kindPoweredRail, kindPlainRail, kindDetectorRail:
		t.railComponent(c, pos, block, load)
	case kindWire:
		// A new component starts at no power, and the block follows it.
		if comp := c.sys.Create(p, redstone.KindWire, redstone.Down); comp != nil {
			// One that goes on keeps its look until its chunk ticks.
			if _, ok := c.restoring[p]; !ok && int32(comp.Strength()) != intState(states, statename.RedstoneSignal) {
				t.setByCircuit(c, pos, t.With(block, statename.RedstoneSignal, int32(comp.Strength())))
			}
		}
	case kindTorch:
		comp := c.sys.Component(p, redstone.KindTorch)
		if comp == nil {
			comp = c.sys.Create(p, redstone.KindTorch, TorchFace(states))
			if comp != nil {
				comp.SetTorchOn(name == blockname.RedstoneTorch)
			}
		}
	case kindBlock:
		if comp := c.sys.Create(p, redstone.KindProducer, redstone.NoFace); comp != nil {
			comp.SetStrength(fullPower)
		}
	case kindLamp:
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetSideInput(true)
			comp.SetFromCapacitor(false)
		}
	case kindRepeater:
		if comp := c.sys.Create(p, redstone.KindRepeater, cardinalFace(states)); comp != nil {
			comp.SetAttach(true)
			comp.SetDelay(intState(states, statename.RepeaterDelay))
			if name == blockname.PoweredRepeater {
				comp.SetStrength(fullPower)
			}
		}
	case kindComparator:
		created := c.sys.Component(p, redstone.KindComparator) == nil
		if comp := c.sys.Create(p, redstone.KindComparator, cardinalFace(states)); comp != nil {
			comp.SetAttach(true)
			comp.SetSubtract(bitState(states, statename.OutputSubtractBit))
			e := t.ensureComparator(c.r, pos)
			if created && load {
				comp.LoadSignal(e.signal)
			}
		}
	case kindLever:
		if comp := c.sys.Create(p, redstone.KindProducer, LeverFace(states)); comp != nil {
			comp.SetStrength(onOff(bitState(states, statename.OpenBit)))
			comp.SetAttach(true)
			comp.SetAllowUp(true)
		}
	case kindButton:
		dir := faceFromIndex(intState(states, statename.FacingDirection)).Opposite()
		if comp := c.sys.Create(p, redstone.KindProducer, dir); comp != nil {
			comp.SetStrength(onOff(bitState(states, statename.ButtonPressedBit)))
			comp.SetAttach(true)
			comp.SetAllowUp(true)
		}
	case kindDoor:
		// The open state seeds a new consumer only: a player opening the door changes
		// its state too, and taking that as power would make the circuit shut it again.
		created := c.sys.Component(p, redstone.KindConsumer) == nil
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			if created {
				comp.SetStrength(onOff(bitState(states, statename.OpenBit)))
			}
			comp.SetHalfPulse(true)
		}
	case kindTrapdoor:
		created := c.sys.Component(p, redstone.KindConsumer) == nil
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			if created {
				comp.SetStrength(onOff(bitState(states, statename.OpenBit)))
			}
			comp.SetAllowUp(true)
			comp.SetHalfPulse(true)
			comp.SetIgnoreFirst(true)
		}
	case kindGate:
		created := c.sys.Component(p, redstone.KindConsumer) == nil
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			if created {
				comp.SetStrength(onOff(bitState(states, statename.OpenBit)))
			}
			comp.SetAllowUp(true)
		}
	case kindHopper:
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetStrength(onOff(bitState(states, statename.ToggleBit)))
			comp.SetAllowUp(true)
			// As BDS 1.26.70 (measured): the only block wire may not run down from.
			comp.SetAllowDown(false)
		}
	case kindShelf:
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetStrength(onOff(bitState(states, statename.PoweredBit)))
			// As BDS 1.26.70 (measured): no power from a capacitor's own side, the rest default.
			comp.SetFromCapacitor(false)
		}
	case kindDispenser:
		// A dispenser, dropper or crafter is solid to the circuit as in BDS: wire does not
		// run up past it, and wire reaching it counts as strong power, which a torch on
		// its side hears and turns off for. Nothing else takes power from it.
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetStrength(onOff(bitState(states, statename.TriggeredBit)))
			comp.SetSideInput(true)
			comp.SetHalfPulse(true)
			comp.SetFromCapacitor(false)
		}
	case kindPiston:
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetAnyDirection(true)
			comp.SetAllowUp(true)
			comp.SetBlockedFace(pistonBlockedFace(block, t))
		}
	case kindObserver:
		if comp := c.sys.Create(p, redstone.KindPulse, observerFace(states)); comp != nil {
			comp.SetAttach(true)
			comp.SetAllowUp(true)
			powered := bitState(states, statename.PoweredBit)
			switch {
			case powered && load:
				comp.SetStrength(fullPower)
			case powered:
				// A new observer starts off, however it came to be set.
				t.setByCircuit(c, pos, t.With(block, statename.PoweredBit, flag(false)))
			}
		}
	case kindPlate:
		if comp := c.sys.Create(p, redstone.KindProducer, redstone.Down); comp != nil {
			comp.SetStrength(t.plateState(block))
			comp.SetAttach(true)
			comp.SetAllowUp(true)
		}
	case kindDaylight:
		if comp := c.sys.Create(p, redstone.KindProducer, redstone.Down); comp != nil {
			comp.SetStrength(intState(states, statename.RedstoneSignal))
			comp.SetAllowUp(true)
		}
		t.ensureDaylight(c.r, pos)
	case kindTarget:
		targetConducts(c, p)
	case kindTrapped, kindJukebox:
		if comp := c.sys.Create(p, redstone.KindProducer, redstone.Down); comp != nil {
			comp.SetAttach(true)
			comp.SetAllowUp(true)
		}
	case kindHook:
		f := hookHolders[hookDirection(states)]
		if comp := c.sys.Create(p, redstone.KindProducer, f); comp != nil {
			comp.SetStrength(onOff(bitState(states, statename.PoweredBit)))
			comp.SetAttach(true)
			comp.SetAllowUp(true)
		}
	case kindNote:
		// As in BDS, a note block passes power on like the solid block it is, so dust
		// on top turns off a torch on its side; the lamp has the same setting.
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetSideInput(true)
			comp.SetFromCapacitor(false)
		}
	case kindStructure:
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetAllowUp(true)
		}
	case kindBell, kindDripleaf:
		// As BDS 1.26.70 (measured): set as the lamp is.
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetSideInput(true)
			comp.SetFromCapacitor(false)
		}
	case kindTNT, kindShrieker:
		// Measured on a running BDS 1.26.70: a consumer that takes no power from a
		// capacitor's own side and keeps every other default. Power does nothing to a
		// shrieker; TNT reacts to it elsewhere.
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetFromCapacitor(false)
		}
	case kindShulker:
		shulkerConsumer(c, p)
	case kindCommand:
		// As BDS 1.26.70 (measured): made by the same pass as the lamp's and set as the lamp
		// is, whatever way the block faces; no source of power.
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetSideInput(true)
			comp.SetFromCapacitor(false)
		}
	case kindHead:
		// As BDS's skull: a consumer facing down that accepts a half pulse. Its strength is
		// read by the head's block entity each tick; the block itself never changes.
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetHalfPulse(true)
		}
	case kindBulb:
		// As BDS's copper bulb: a consumer facing down that passes no power on from its
		// side input and takes none from a capacitor's own side.
		if comp := c.sys.Create(p, redstone.KindConsumer, redstone.Down); comp != nil {
			comp.SetFromCapacitor(false)
		}
	case kindRod:
		t.rodComponent(c, p, states)
	case kindLectern:
		t.lecternComponent(c, p, states)
	case kindSculk:
		t.sculkComponent(c, p, name, states)
	}
}

// Loaded implements redstone.World.
func (c *regionCircuit) Loaded(p redstone.Pos) bool {
	_, ok := c.r.Block(fromPos(p), 0)
	return ok
}

// ChunksLoaded implements redstone.World.
func (c *regionCircuit) ChunksLoaded(p redstone.Pos, radius int32) bool {
	for x := p.X - radius; x <= p.X+radius; x += 16 {
		for z := p.Z - radius; z <= p.Z+radius; z += 16 {
			if !c.Loaded(redstone.Pos{X: x, Y: p.Y, Z: z}) {
				return false
			}
		}
	}
	return true
}

// BlockPower implements redstone.World.
func (c *regionCircuit) BlockPower(p redstone.Pos) redstone.Power {
	block, ok := c.r.Block(fromPos(p), 0)
	if !ok {
		return redstone.PowerNone
	}
	if int(block) < len(c.t.power) {
		return c.t.power[block]
	}
	return redstone.PowerNone
}

// PowerChanged implements redstone.World: the block's onRedstoneUpdate.
func (c *regionCircuit) PowerChanged(p redstone.Pos, strength, previous int16, first bool) {
	t, pos := c.t, fromPos(p)
	block, ok := c.r.Block(pos, 0)
	if !ok {
		return
	}
	on := strength > 0
	name := t.blocks.Name(block)
	switch t.kind(block) {
	case kindWire:
		t.setByCircuit(c, pos, t.With(block, statename.RedstoneSignal, int32(strength)))
	case kindTorch:
		t.updateTorch(c, pos, block, name, on)
	case kindLamp:
		if on {
			c.r.CancelTick(pos, block)
			if name != blockname.LitRedstoneLamp {
				t.setByCircuit(c, pos, t.named(blockname.LitRedstoneLamp, block))
			}
		} else {
			c.r.ScheduleTick(pos, block, t.settings.Get().Lamp.OffDelay, 0)
		}
	case kindRepeater:
		next := block
		if want := choose(on, blockname.PoweredRepeater, blockname.UnpoweredRepeater); want != name {
			next = t.named(want, block)
		}
		// BDS 1.26.70 shows a side input's lock in the locked state; the swap above keeps it.
		if comp := c.sys.Component(p, redstone.KindRepeater); comp != nil {
			if locked := flag(comp.Locked()); t.blocks.States(next)[statename.Locked] != locked {
				next = t.With(next, statename.Locked, locked)
			}
		}
		t.setByCircuit(c, pos, next)
	case kindComparator:
		t.updateComparator(c, pos, block, strength, previous)
	case kindDoor:
		if !first {
			t.updateDoor(c, pos, block, p, on)
		}
	case kindHopper:
		t.setByCircuit(c, pos, t.With(block, statename.ToggleBit, flag(on)))
	case kindShelf:
		t.shelfPower(c, pos, block, on)
	case kindPoweredRail, kindPlainRail:
		t.railPower(c, pos, block, strength, first)
	case kindNote:
		if !first {
			t.notePower(c.r, pos, on)
		}
	case kindBulb:
		// BDS changes nothing yet: a tick one game tick later reads the power again.
		if on != bitState(t.blocks.States(block), statename.PoweredBit) {
			c.r.ScheduleTick(pos, block, bulbDelay, 0)
		}
	case kindTNT:
		if on && t.powerTNT != nil {
			t.powerTNT(c.r, pos)
		}
	case kindStructure:
		if t.powerStructure != nil {
			t.powerStructure(c.r, pos, on)
		}
	case kindCommand:
		if t.powerCommand != nil {
			t.powerCommand(c.r, pos, on)
		}
	case kindDripleaf:
		if on && t.powerDripleaf != nil {
			t.powerDripleaf(c.r, pos)
		}
	case kindDispenser:
		triggered := bitState(t.blocks.States(block), statename.TriggeredBit)
		switch {
		case on && !triggered:
			t.setByCircuit(c, pos, t.With(block, statename.TriggeredBit, flag(true)))
			c.r.ScheduleTick(pos, t.With(block, statename.TriggeredBit, flag(true)), t.settings.Get().Dispenser.Delay, 0)
		case !on && triggered:
			t.setByCircuit(c, pos, t.With(block, statename.TriggeredBit, flag(false)))
		}
	case kindTrapdoor, kindGate:
		if !first {
			c.sys.Lock(true)
			blockuse.SetPowered(t.blocks, c.r, pos, block, on)
			c.sys.Lock(false)
		}
	}
}

// updateTorch swaps a torch's lit and unlit forms; burning out fizzes.
func (t *Ticker) updateTorch(c *regionCircuit, pos cube.Pos, block uint32, name string, on bool) {
	if on {
		if name != blockname.RedstoneTorch {
			t.setByCircuit(c, pos, t.named(blockname.RedstoneTorch, block))
		}
		return
	}
	if name == blockname.UnlitRedstoneTorch {
		return
	}
	if comp := c.sys.Component(toPos(pos), redstone.KindTorch); comp != nil && comp.BurntOut() {
		blockuse.Sound(t.blocks, c.r, pos, packet.SoundEventFizz, block)
	}
	t.setByCircuit(c, pos, t.named(blockname.UnlitRedstoneTorch, block))
}

// updateDoor opens a door when either half has power.
func (t *Ticker) updateDoor(c *regionCircuit, pos cube.Pos, block uint32, p redstone.Pos, on bool) {
	other := redstone.Up
	if bitState(t.blocks.States(block), statename.UpperBlockBit) {
		other = redstone.Down
	}
	if !on && c.sys.Strength(p.Side(other)) > 0 {
		on = true
	}
	c.sys.Lock(true)
	blockuse.SetPowered(t.blocks, c.r, pos, block, on)
	c.sys.Lock(false)
}

// setByCircuit sets a block because of the circuit, so it does not rebuild it.
func (t *Ticker) setByCircuit(c *regionCircuit, pos cube.Pos, block uint32) {
	c.sys.Lock(true)
	// BDS tells the neighbours only of a real change: anything else would wake observers.
	if old, ok := c.r.Block(pos, 0); ok && old != block && c.r.SetBlock(pos, 0, block) {
		c.r.UpdateNeighbours(pos)
	}
	c.sys.Lock(false)
}
