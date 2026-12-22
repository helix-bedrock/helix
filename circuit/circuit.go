// Package circuit connects vanilla's redstone blocks to the redstone library, as
// BDS 1.26.60's blocks do: which component each block makes, and what it does when
// its power changes. Each region has a System of its own; regions that merge or
// split move their components with their chunks, so nothing a player sees changes.
package circuit

import (
	"fmt"
	"maps"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/helix-bedrock/helix-data/data"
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

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// fullPower is the strength of something simply on.
const fullPower = 15

// kind is the vanilla block class a block belongs to.
type kind uint8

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

// kindOf returns the class of the block called name.
func kindOf(name string) kind {
	switch name {
	case blockname.RedstoneWire:
		return kindWire
	case blockname.RedstoneTorch, blockname.UnlitRedstoneTorch:
		return kindTorch
	case blockname.RedstoneBlock:
		return kindBlock
	case blockname.RedstoneLamp, blockname.LitRedstoneLamp:
		return kindLamp
	case blockname.PoweredRepeater, blockname.UnpoweredRepeater:
		return kindRepeater
	case blockname.PoweredComparator, blockname.UnpoweredComparator:
		return kindComparator
	case blockname.Lever:
		return kindLever
	case blockname.Piston, blockname.StickyPiston:
		return kindPiston
	case blockname.Hopper:
		return kindHopper
	case blockname.Dispenser, blockname.Dropper, blockname.Crafter:
		return kindDispenser
	case blockname.Bell:
		return kindBell
	case blockname.Observer:
		return kindObserver
	case blockname.Noteblock:
		return kindNote
	case blockname.Target:
		return kindTarget
	case blockname.TrappedChest:
		return kindTrapped
	case blockname.BigDripleaf:
		return kindDripleaf
	case blockname.DaylightDetector, blockname.DaylightDetectorInverted:
		return kindDaylight
	case blockname.TripwireHook:
		return kindHook
	case blockname.TripWire:
		return kindTripWire
	case nameTNT:
		return kindTNT
	case blockname.StructureBlock:
		return kindStructure
	case blockname.CommandBlock, blockname.RepeatingCommandBlock, blockname.ChainCommandBlock:
		return kindCommand
	case blockname.Jukebox:
		return kindJukebox
	case blockname.SculkSensor, blockname.CalibratedSculkSensor:
		return kindSculk
	case blockname.SculkShrieker:
		return kindShrieker
	case blockname.SculkCatalyst:
		return kindCatalyst
	case blockname.SkeletonSkull, blockname.WitherSkeletonSkull, blockname.ZombieHead, blockname.PlayerHead,
		blockname.CreeperHead, blockname.DragonHead, blockname.PiglinHead:
		return kindHead
	}
	if k, ok := railKind(name); ok {
		return k
	}
	switch {
	case strings.HasSuffix(name, "_pressure_plate"):
		return kindPlate
	case strings.HasSuffix(name, "_button"):
		return kindButton
	case strings.HasSuffix(name, "_door"):
		return kindDoor
	case strings.HasSuffix(name, "trapdoor"):
		return kindTrapdoor
	case strings.HasSuffix(name, "fence_gate"):
		return kindGate
	case isShelf(name):
		return kindShelf
	case isRodName(name):
		return kindRod
	case strings.HasSuffix(name, "copper_bulb"):
		return kindBulb
	case strings.HasSuffix(name, "shulker_box"):
		return kindShulker
	case name == blockname.Lectern:
		return kindLectern
	}
	return kindNone
}

// componentKind is the component a block class makes.
func componentKind(k kind) redstone.Kind {
	switch k {
	case kindWire:
		return redstone.KindWire
	case kindTorch:
		return redstone.KindTorch
	case kindRepeater:
		return redstone.KindRepeater
	case kindComparator:
		return redstone.KindComparator
	case kindTarget:
		// Until a hit makes it a producer for a while.
		return redstone.KindPowered
	case kindBlock, kindLever, kindButton, kindPlate, kindTrapped, kindDaylight, kindHook, kindJukebox,
		kindRod, kindLectern, kindSculk:
		return redstone.KindProducer
	case kindObserver:
		return redstone.KindPulse
	case kindPoweredRail:
		return redstone.KindRail
	case kindDetectorRail:
		return redstone.KindProducer
	}
	return redstone.KindConsumer
}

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
	wireStates []atomic.Pointer[[wireCombos]uint32]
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
	t.wireStates = make([]atomic.Pointer[[wireCombos]uint32], blocks.Count())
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
		t.kinds[id] = kindOf(name)
		t.joins[id] = joinOf(name)
		t.signals[id] = signalOf(name)
		t.reads[id] = readsThrough(flags[name]) && !signalSource(name)
		t.arms[id] = name == blockname.PistonArmCollision || name == blockname.StickyPistonArmCollision
		answer := table[name].Power
		if c := table[name]; c.State != "" {
			answer = c.Values[fmt.Sprint(blocks.States(id)[c.State])]
		}
		switch answer {
		case "conductor":
			t.power[id], t.stops[id] = redstone.PowerConductor, !signalSource(name)
		case "insulator":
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
			if t.isArm(block) {
				t.armNeighbour(r, pos, block)
			}
		}
	}
	t.BlockTicker.NeighbourChanged(r, pos, from, block, layer)
}

// tickWireAround has the wire on the levels above and below pos look at its
// connections next tick: it is not next to pos, so it hears nothing else. When
// wire went away every one does; when wire came only those that would change.
func (t *Ticker) tickWireAround(c *regionCircuit, pos cube.Pos, removed bool) {
	for _, f := range wireSides {
		n := fromPos(toPos(pos).Side(f.face))
		for _, dy := range [...]int{1, -1} {
			at := cube.Pos{n[0], n[1] + dy, n[2]}
			b, ok := c.r.Block(at, 0)
			if ok && t.kind(b) == kindWire && (removed || t.wireState(c.r, at, b) != b) {
				c.r.ScheduleTick(at, b, 1, 0)
			}
		}
	}
}

// wireSides are the four sides of wire with their states, in the order BDS reads
// them.
var wireSides = [...]struct {
	state string
	face  redstone.Face
}{
	{"redstone_north", redstone.North},
	{"redstone_east", redstone.East},
	{"redstone_south", redstone.South},
	{"redstone_west", redstone.West},
}

// Wire connection values.
const (
	wireNone = iota
	wireSide
	wireUp
)

// wireNames are the state values of a connection.
var wireNames = [...]string{"none", "side", "up"}

// wireState is the state wire at pos should have. With one side joined the wire
// runs on straight through; with none it joins all four.
func (t *Ticker) wireState(r *world.Region, pos cube.Pos, block uint32) uint32 {
	var v [4]int
	var cc world.ChunkCache
	// The block above is the same for all four sides: read it once.
	above, _ := r.CachedBlock(&cc, cube.Pos{pos[0], pos[1] + 1, pos[2]}, 0)
	upOpen := !t.stopsWire(above)
	for i, f := range wireSides {
		v[i] = t.wireConnection(r, &cc, pos, f.face, upOpen)
	}
	n, e, s, w := v[0], v[1], v[2], v[3]
	if n|s|v[3] == 0 {
		w = wireSide
	}
	if v[1]|n|s == 0 {
		e = wireSide
	}
	if n|v[1]|v[3] == 0 {
		n = wireSide
	}
	if s|v[1]|v[3] == 0 {
		s = wireSide
	}
	return t.wireStateOf(block, n, e, s, w)
}

// wireCombos is how many sets of connections wire has: three values on each of four sides.
const wireCombos = 81

// wireStateOf is block with its connection states set to n, e, s and w, or block if it
// has no such state. The registry never changes, so the answer is looked up once per
// state and set of connections; filling a table twice at once is harmless, as both fill
// it the same.
func (t *Ticker) wireStateOf(block uint32, n, e, s, w int) uint32 {
	if int(block) >= len(t.wireStates) {
		return t.lookupWireState(block, n, e, s, w)
	}
	tab := t.wireStates[block].Load()
	if tab == nil {
		tab = new([wireCombos]uint32)
		for i := range tab {
			tab[i] = t.lookupWireState(block, i/27, i/9%3, i/3%3, i%3)
		}
		t.wireStates[block].Store(tab)
	}
	return tab[n*27+e*9+s*3+w]
}

// lookupWireState is wireStateOf through the registry.
func (t *Ticker) lookupWireState(block uint32, n, e, s, w int) uint32 {
	next := maps.Clone(t.blocks.States(block))
	for i, val := range [...]int{n, e, s, w} {
		next[wireSides[i].state] = wireNames[val]
	}
	if id, ok := t.blocks.StateID(t.blocks.Name(block), next); ok {
		return id
	}
	return block
}

// refreshWire gives the wire at pos the connections it should have.
func (t *Ticker) refreshWire(c *regionCircuit, pos cube.Pos) {
	block, ok := c.r.Block(pos, 0)
	if !ok || t.kind(block) != kindWire {
		return
	}
	if id := t.wireState(c.r, pos, block); id != block {
		t.setByCircuit(c, pos, id)
	}
}

// wireConnection is how wire at pos joins the block on side f. Wire one level up
// comes first, unless a conductor above stops it, then what is on the side, then
// wire one level down, unless a conductor on the side stops it. upOpen is whether the block
// above pos lets wire run up (stopsWire is false for it).
func (t *Ticker) wireConnection(r *world.Region, cc *world.ChunkCache, pos cube.Pos, f redstone.Face, upOpen bool) int {
	side := fromPos(toPos(pos).Side(f))
	aboveSide := cube.Pos{side[0], side[1] + 1, side[2]}
	if upOpen {
		if b, ok := r.CachedBlock(cc, aboveSide, 0); ok && t.kind(b) == kindWire && t.attach.WireSurvives(r, aboveSide) {
			if s, ok := r.CachedBlock(cc, side, 0); ok && t.attach.Supports(s, cube.Face(f.Opposite())) {
				return wireUp
			}
			return wireSide
		}
	}
	b, ok := r.CachedBlock(cc, side, 0)
	if !ok {
		return wireNone
	}
	if t.joinsWire(b, f) {
		return wireSide
	}
	if t.stopsWire(b) {
		return wireNone
	}
	if under, ok := r.CachedBlock(cc, cube.Pos{side[0], side[1] - 1, side[2]}, 0); ok && t.kind(under) == kindWire {
		return wireSide
	}
	return wireNone
}

// stopsWire is whether a state keeps wire from running up or down past it.
func (t *Ticker) stopsWire(block uint32) bool {
	return int(block) < len(t.stops) && t.stops[block]
}

// joinsWire is whether wire connects to a state on its side f.
func (t *Ticker) joinsWire(block uint32, f redstone.Face) bool {
	if int(block) >= len(t.joins) {
		return false
	}
	switch t.joins[block] {
	case joinAll:
		return true
	case joinLine:
		d := cardinalFace(t.blocks.States(block))
		return f == d || f == d.Opposite()
	case joinFacing:
		states := t.blocks.States(block)
		if v, ok := states[statename.FacingDirection].(int32); ok {
			return faceFromIndex(v) == f
		}
		return observerFace(states) == f
	case joinNotFront:
		return t.pistonFront(block) != f.Opposite()
	}
	return false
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
				t.setByCircuit(c, pos, t.with(block, statename.RedstoneSignal, int32(comp.Strength())))
			}
		}
	case kindTorch:
		comp := c.sys.Component(p, redstone.KindTorch)
		if comp == nil {
			comp = c.sys.Create(p, redstone.KindTorch, torchFace(states))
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
		if comp := c.sys.Create(p, redstone.KindProducer, leverFace(states)); comp != nil {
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
				t.setByCircuit(c, pos, t.with(block, statename.PoweredBit, flag(false)))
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
		t.setByCircuit(c, pos, t.with(block, statename.RedstoneSignal, int32(strength)))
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
				next = t.with(next, statename.Locked, locked)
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
		t.setByCircuit(c, pos, t.with(block, statename.ToggleBit, flag(on)))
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
			t.setByCircuit(c, pos, t.with(block, statename.TriggeredBit, flag(true)))
			c.r.ScheduleTick(pos, t.with(block, statename.TriggeredBit, flag(true)), t.settings.Get().Dispenser.Delay, 0)
		case !on && triggered:
			t.setByCircuit(c, pos, t.with(block, statename.TriggeredBit, flag(false)))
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
	if bitState(t.blocks.States(block), "upper_block_bit") {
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

// withEntry is one answer of with: block with key set to v is id.
type withEntry struct {
	key string
	v   any
	id  uint32
}

// maxWiths is how many answers with keeps for one block state: far more than any
// block's circuit code asks for.
const maxWiths = 32

// with returns block with one state changed. The registry never changes, so each answer
// is looked up once and kept with the block state; a value of any type but the ones block
// states hold is looked up every time.
func (t *Ticker) with(block uint32, key string, v any) uint32 {
	switch v.(type) {
	case uint8, int32, string, bool:
	default:
		return t.lookupWith(block, key, v)
	}
	if int(block) >= len(t.withs) {
		return t.lookupWith(block, key, v)
	}
	slot := &t.withs[block]
	old := slot.Load()
	if old != nil {
		for _, e := range *old {
			if e.key == key && e.v == v {
				return e.id
			}
		}
	}
	id := t.lookupWith(block, key, v)
	for old == nil || len(*old) < maxWiths {
		var next []withEntry
		if old != nil {
			next = append(next, *old...)
		}
		next = append(next, withEntry{key: key, v: v, id: id})
		if slot.CompareAndSwap(old, &next) {
			break
		}
		old = slot.Load()
	}
	return id
}

// lookupWith is with through the registry.
func (t *Ticker) lookupWith(block uint32, key string, v any) uint32 {
	states := t.blocks.States(block)
	if _, ok := states[key]; !ok {
		return block
	}
	next := maps.Clone(states)
	next[key] = v
	if id, ok := t.blocks.StateID(t.blocks.Name(block), next); ok {
		return id
	}
	return block
}

// named returns the state of the block called name with block's states.
func (t *Ticker) named(name string, block uint32) uint32 {
	if id, ok := t.blocks.StateID(name, t.blocks.States(block)); ok {
		return id
	}
	return block
}

// toPos and fromPos change between the engine's positions and the library's.
func toPos(p cube.Pos) redstone.Pos {
	return redstone.Pos{X: int32(p[0]), Y: int32(p[1]), Z: int32(p[2])} //nolint:gosec // block positions fit
}

func fromPos(p redstone.Pos) cube.Pos { return cube.Pos{int(p.X), int(p.Y), int(p.Z)} }

// torchFace is BDS's component direction of a torch: the side its holder is on,
// down for the floor.
func torchFace(states map[string]any) redstone.Face {
	v, _ := states[statename.TorchFacingDirection].(string)
	switch v {
	case "west":
		return redstone.West
	case "east":
		return redstone.East
	case "north":
		return redstone.North
	case "south":
		return redstone.South
	}
	return redstone.Down
}

// cardinalFace is the face of a cardinal direction state.
func cardinalFace(states map[string]any) redstone.Face {
	v, _ := states[statename.CardinalDirection].(string)
	switch v {
	case "south":
		return redstone.South
	case "west":
		return redstone.West
	case "east":
		return redstone.East
	}
	return redstone.North
}

// leverFace is the side a lever's holder is on.
func leverFace(states map[string]any) redstone.Face {
	v, _ := states[statename.LeverDirection].(string)
	switch v {
	case "east":
		return redstone.West
	case "west":
		return redstone.East
	case "south":
		return redstone.North
	case "north":
		return redstone.South
	case "up_north_south", "up_east_west":
		return redstone.Down
	}
	return redstone.Up
}

// faceFromIndex is a facing_direction value as a face.
func faceFromIndex(i int32) redstone.Face {
	if i < 0 || i >= int32(redstone.NoFace) {
		return redstone.Down
	}
	return redstone.Face(i) //nolint:gosec // checked above
}

// intState reads a whole number state, 0 if it is missing.
func intState(states map[string]any, key string) int32 {
	v, _ := states[key].(int32)
	return v
}

// bitState reads a bit state, false if it is missing.
func bitState(states map[string]any, key string) bool {
	v, _ := states[key].(uint8)
	return v != 0
}

// onOff is the strength of something on or off.
func onOff(on bool) int32 {
	if on {
		return fullPower
	}
	return 0
}

// flag is a bit state's value.
func flag(on bool) uint8 {
	if on {
		return 1
	}
	return 0
}

// choose returns a if c, else b.
func choose(c bool, a, b string) string {
	if c {
		return a
	}
	return b
}
