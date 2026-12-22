package world

import (
	"cmp"
	"math"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// Entity is the part every entity shares (API_DESIGN.md, "Players and
// entities"): its IDs, position and rotation. It belongs to the region of
// the chunk it stands in; a player's entity belongs to the region of its
// Viewer and sees the entities around it.
//
// Any other entity lives in loaded chunks only, as in BDS: it cannot move
// into a chunk that is not loaded, goes to the region that owns its new
// chunk at the end of the tick it moved there, and is unloaded with its
// chunk (the Unloaded hook keeps it, to be added again later).
type Entity struct {
	d    *Dimension
	conf EntityConfig

	// region is the region the entity belongs to. Guarded by d.mu; set through setRegion.
	region *Region
	// regionNow is region again, for Region to read without taking d.mu: thinking
	// entities ask for it in parallel, and the dimension-wide lock was their bottleneck.
	regionNow atomic.Pointer[Region]

	// tags are its tags, nil for none; the slice is never changed, only swapped.
	tags atomic.Pointer[[]string]

	// removed is set from anywhere by Remove.
	inMu    sync.Mutex
	removed bool
	// unloaded is set once its chunk unloaded: what is queued on it then goes to the entity
	// made of its save. Guarded by inMu.
	unloaded bool
	// todo is what commands of other regions queued on it (Do), and seen what they see of it,
	// nil until its region wrote it down (publishSeen). Guarded by inMu.
	todo []func(*Region, *Entity)
	seen *seenState
	// rollAt is its place on the dimension's roll, from 1; 0 while it is not there. Guarded
	// by the roll's lock.
	rollAt int

	// Owned by the entity's region.
	pos      mgl32.Vec3
	rot      Rotation
	onGround bool
	tick     uint64
	chunk    mcdb.ChunkPos
	moved    bool
	gone     bool
	// tied are the chunks and players to be saved with a player (ties.go), nil for none.
	tied *tieGroup
	// pass is its passage to another region (ties.go), nil for none.
	pass *passage
	// stray is set while the entity is kept in a chunk its position has left (Region.strays),
	// since the world's count of chunk checks (Scheduler.checks) was strayAt.
	stray   bool
	strayAt uint64
	// crossing is set while the entity waits in Region.crossing for its new chunk.
	crossing bool
	// acts is the region's tick count when it was last marked to tick (Region.act).
	acts uint64
	// ownerSlot and flightSlot are its places in the world's lists of entities and of
	// projectiles, counted from 1, 0 for none (Scheduler.takeSlots).
	ownerSlot, flightSlot int32
	// entered is when the entity came into its chunk, in the world's count of such entries
	// (Scheduler.entries): its chunk's lists are ordered by it.
	entered uint64
	// box is the actor's box as its owner last set it (SetActorBox). actors is the chunk
	// list it is in and slot its place there, where a copy of box is kept with the others'
	// for AppendActorsTouching; nil while it is in none.
	box    actorBox
	actors *actorList
	slot   int
	// past are its earlier positions (AppendPast).
	past pastMoves
	// keepTick is the region tick (Region.ticks) the entity ticks in although the world's
	// ticks are frozen (Region.KeepTicking).
	keepTick uint64
	// known are the entities this player was shown, and whether the last
	// scan saw them. Players only.
	known map[*Entity]known
	// forgot are the unique IDs of the entities this player was still shown when it was
	// taken out of its region, for the move to another dimension to remove them from the
	// client (Forgotten). Players only.
	forgot []int64
	// inverted are the entities, by unique ID, this player sees the other way from their
	// default (InvertVisibility). Players only.
	inverted map[int64]struct{}
	// hidden hides the entity from every player whose own exceptions do not show it
	// (SetVisibleByDefault). Set from anywhere; players read it while they see in parallel.
	hidden atomic.Bool
	// spawn caches the spawn packets for the region tick they were built in: regions count
	// their own ticks, so an entity that moved on to another region at the same count must
	// not show the old ones. spawnMu guards them: players see entities in parallel
	// (updateVisibility).
	spawnMu   sync.Mutex
	spawn     []packet.Packet
	spawnIn   *Region
	spawnTick uint64
}

// outItem is a packet the movement phase sends: to the players who see from, or to the
// player to alone.
type outItem struct {
	from, to *Entity
	pk       packet.Packet
	// raw is pk encoded once for everyone (encodeOutbox), nil if it could not be.
	raw []byte
}

type known struct {
	id   int64
	seen bool
}

// Rotation is an entity's rotation in degrees.
type Rotation struct {
	Pitch, Yaw, HeadYaw float32
}

// Movement is where an entity moved to.
type Movement struct {
	Pos      mgl32.Vec3
	Rot      Rotation
	OnGround bool
	// Tick is the client's tick of a player's movement.
	Tick uint64
	// Teleport puts the entity in its new chunk at once even out of a chunk that does not
	// tick, where any other move leaves it behind (Region.settleStrays), as BDS's /tp does.
	Teleport bool
}

// EntityConfig describes an entity added with [Dimension.AddEntity]. The
// hooks run on the entity's region tick and must not block.
type EntityConfig struct {
	UniqueID  int64
	RuntimeID uint64
	Pos       mgl32.Vec3
	Rot       Rotation
	// Viewer makes the entity a player's: it moves with the viewer between
	// regions and is shown every entity within BDS's 57-chunk disc.
	Viewer *Viewer
	// Owner is what the entity belongs to, for whoever finds it with
	// [Region.AppendEntitiesIn].
	Owner any
	// Actor puts the entity in the lists [Region.AppendActorsIn] reads, besides the full
	// ones: set it for the entities area searches for living things want (players, mobs),
	// so those searches skip the items, clouds and projectiles around them. It is read when
	// the entity is added.
	Actor bool
	// Spawn returns the packets that show the entity to a player seeing it
	// for the first time. Built once per tick and shared by every player. In a
	// crowded region players are shown entities in parallel, so Spawn, SpawnFor,
	// VisibleTo and StaySeen may run while other entities' do; they must only
	// read, and Spawn is never run twice at once for one entity.
	Spawn func(e *Entity) []packet.Packet
	// Move returns the packet that moves the entity for the players who see
	// it, built once per tick it moved; nil sends nothing.
	Move func(e *Entity) packet.Packet
	// Physics runs every tick before any entity's Think, for every entity at once (on several
	// cores in a crowded region), with Think's rules: it moves the entity by what it decided
	// last tick. BDS runs its movement systems over every actor before its AI systems, so an
	// entity's AI sees the others where they moved to this tick.
	Physics func(e *Entity)
	// Publish runs after every entity's Physics and before any Think, for every entity at
	// once: it updates what the others read of the entity while they think, and must not
	// read any other entity.
	Publish func(e *Entity)
	// Serial runs after every entity's Publish and before any Think, one entity at a time
	// on the region's goroutine, the newest entity first, as BDS's systems visit actors one
	// after another. Unlike Think it may change other entities' state directly, and the
	// entities after it see that change. Mob goals run here.
	Serial func(e *Entity)
	// Think runs every tick just before Input, for every entity at once: a crowded
	// region spreads the calls over idle cores (Region.Parallel), so Think may only read the
	// region and other entities and change the entity's own state. What it does to anything
	// else it queues for Input, which applies it one entity at a time. Mob AI thinks here.
	Think func(e *Entity)
	// Input runs every tick after Think: the players' in runtime ID order before the chunks
	// tick (a player handles the packets it queued here), any other entity's after the
	// chunks' block ticks and block entities, as BDS ticks actors after its chunks. Those
	// run the newest first, as BDS's do (Region.actInOrder).
	Input func(e *Entity)
	// Flight runs after every entity's Input, one entity at a time on the region's
	// goroutine, chunk by chunk and in a chunk the first to come into it first. BDS
	// moves its projectiles so, in a pass of their own after the actors' ticks, and each
	// sees the others where they are by then: those before it in this tick's order have
	// moved, those after it have not.
	Flight func(e *Entity)
	// TickAnywhere runs Physics, Publish, Serial, Think, Input and Flight even while the entity's chunk is not ticking. Without
	// it an entity that is not a player's stands still where no simulation zone or ticking
	// ticket reaches, as BDS ticks actors only in ticking chunks; a player's always ticks.
	TickAnywhere bool
	// Added runs once when Dimension.Add has put the entity in its region, before any player is
	// shown it and before its first tick, on the region's tick. Nil does nothing.
	Added func(e *Entity)
	// Removed runs once the entity was removed, with its last state.
	Removed func(e *Entity)
	// Unloaded runs when the chunk of an entity that is not a player's
	// unloads, with its last state. The entity is then gone from the world,
	// as if removed, and is added again with AddEntity when wanted. Nil
	// drops it.
	Unloaded func(e *Entity)
	// Save returns what the entity is saved as with its chunk; false saves
	// nothing. Nil means the entity is not saved. It runs on its region's
	// tick, and the result must not be changed afterwards.
	Save func(e *Entity) (chunk.Entity, bool)
	// SavePlayer returns the data a player is saved with, for the chunks and players it moved
	// items to or from, which are saved in one commit with it (Region.SaveTied); false leaves the
	// player out. It runs on its region's tick, also while Removed runs, and the data must not be
	// changed afterwards. Nil saves no player.
	SavePlayer func(e *Entity) (mcdb.LinkedPlayer, bool)
	// VisibleTo decides which players see the entity; nil is everyone in
	// range. It runs each tick for each player in range, so a rule that
	// changes its answer takes effect by itself: a player who may not see the
	// entity is sent nothing about it, and one who loses sight of it is told
	// it is gone. Change it with [Entity.SetVisibleTo].
	VisibleTo func(player *Entity) bool
	// StaySeen, if set, keeps the entity shown to a player who already sees it after it
	// leaves that player's disc, for as long as it returns true and the two share a region.
	StaySeen func(player *Entity) bool
	// SpawnFor replaces Spawn with packets built for one player, not shared.
	// Change it with [Entity.SetSpawnFor].
	SpawnFor func(player *Entity) []packet.Packet
}

// SetVisibleTo changes the entity's VisibleTo. Runs: owner.
func (e *Entity) SetVisibleTo(fn func(player *Entity) bool) { e.conf.VisibleTo = fn }

// SetSpawnFor changes the entity's SpawnFor. Runs: owner.
func (e *Entity) SetSpawnFor(fn func(player *Entity) []packet.Packet) { e.conf.SpawnFor = fn }

// Send sends pk to the players who see the entity, and no one else. Runs:
// owner.
func (e *Entity) Send(pk packet.Packet) {
	if r := e.region; r != nil && r.fanout {
		r.outbox = append(r.outbox, outItem{from: e, pk: pk})
		return
	}
	e.EachSeer(func(p *Entity) { p.conf.Viewer.sendEntity(pk) })
}

// SendTo sends pk to one player, given as its entity. Runs: owner of that
// entity.
func (e *Entity) SendTo(pk packet.Packet) {
	if e.conf.Viewer == nil {
		return
	}
	if r := e.region; r != nil && r.fanout {
		r.outbox = append(r.outbox, outItem{to: e, pk: pk})
		return
	}
	e.conf.Viewer.sendEntity(pk)
}

// EachSeer runs fn for each player who sees the entity. Regions keep further
// apart than a player sees, so all of them are in its region. Runs: owner.
func (e *Entity) EachSeer(fn func(player *Entity)) {
	r := e.region
	if r == nil {
		return
	}
	for _, p := range r.players {
		if _, ok := p.known[e]; ok {
			fn(p)
		}
	}
}

// Sees reports whether the player, given as its entity, has been shown other. Runs:
// owner of both (one region).
func (e *Entity) Sees(other *Entity) bool {
	_, ok := e.known[other]
	return ok
}

// Respawn shows the entity again to the players who see it, for a change only
// a spawn carries. Runs: owner.
func (e *Entity) Respawn() {
	r := e.region
	if r == nil {
		return
	}
	e.spawnMu.Lock()
	e.spawn = nil
	e.spawnMu.Unlock()
	gone := &packet.RemoveActor{EntityUniqueID: e.conf.UniqueID}
	e.EachSeer(func(p *Entity) {
		p.conf.Viewer.sendEntity(gone)
		for _, pk := range r.spawnPacketsFor(e, p) {
			p.conf.Viewer.sendEntity(pk)
		}
	})
}

// EntityLoader takes a saved entity of the chunk at pos that just loaded into
// r, normally with [Region.AddLoadedEntity]. False leaves it saved in the chunk
// as it is, as for entity types the engine does not run yet.
type EntityLoader func(r *Region, pos mcdb.ChunkPos, saved chunk.Entity) bool

// SetEntityLoader sets who turns saved entities into live ones. Set it before
// any player joins: chunks loaded earlier keep their entities saved. Runs:
// anywhere.
func (d *Dimension) SetEntityLoader(fn EntityLoader) { d.entityLoader.Store(&fn) }

// AddLoadedEntity adds an entity from the saved data of the chunk at pos,
// which it stays in whatever its position says, until it moves, the chunk ticks or the
// world checks every entity's chunk (see Region.settleStrays). Runs: only in an EntityLoader.
func (r *Region) AddLoadedEntity(pos mcdb.ChunkPos, conf EntityConfig) *Entity {
	e := &Entity{d: r.d, conf: conf, pos: conf.Pos, rot: conf.Rot, chunk: pos}
	r.d.sched.checks.Add(1)
	if chunkOf(conf.Pos) != pos {
		e.stray, e.strayAt = true, r.d.sched.checks.Load()
	}
	r.addEntity(e)
	return e
}

// loadEntities offers the saved entities of a chunk that just loaded to the
// EntityLoader and leaves those it did not take. It reports whether it took
// any.
func (r *Region) loadEntities(c *Chunk) bool {
	load := r.d.entityLoader.Load()
	if load == nil {
		return false
	}
	took := false
	before := r.d.sched.entries.Load()
	kept := c.col.Entities[:0]
	for _, saved := range c.col.Entities {
		if (*load)(r, c.pos, saved) {
			took = true
			continue
		}
		kept = append(kept, saved)
	}
	c.col.Entities = kept
	if took {
		r.turnLoaded(c.pos, before)
	}
	return took
}

// turnLoaded turns round the chunk's list of the entities that came into it after the count of
// entries before: those just loaded. On BDS 1.26.70 projectiles loaded with a chunk fly the
// last saved first, however often they were saved and loaded, while their other ticks stay the
// newest first (measured, helix-bedrock/helix#63).
func (r *Region) turnLoaded(pos mcdb.ChunkPos, before uint64) {
	list := r.byChunk[pos]
	n := len(list)
	for n > 0 && list[n-1].entered > before {
		n--
	}
	loaded := slices.Clone(list[n:])
	for _, e := range loaded {
		dropFrom(r.byChunk, pos, e)
		r.dropActor(e)
	}
	for _, e := range slices.Backward(loaded) {
		e.entered = 0
		r.indexChunk(e)
	}
}

// holdsSaved reports whether a live entity in the chunk at pos is saved with
// it.
func (r *Region) holdsSaved(pos mcdb.ChunkPos) bool {
	for _, e := range r.byChunk[pos] {
		if e.conf.Save != nil {
			return true
		}
	}
	return false
}

// entitiesToSave returns the chunk's saved entities the engine does not run
// plus the live ones, the oldest first, and whether there were any live ones.
func (r *Region) entitiesToSave(c *Chunk) ([]chunk.Entity, bool) {
	all := slices.Clip(c.col.Entities)
	live := false
	here := slices.Clone(r.byChunk[c.pos])
	if c != r.unloading {
		// Those that join at the next turn are in the world for whoever added them: what they
		// hold is gone from there.
		r.eachAdd(c.pos, func(e *Entity) { here = append(here, e) })
	}
	slices.SortFunc(here, byRuntimeID)
	for _, e := range here {
		// One removed this tick is still in the lists: what it held is elsewhere by now.
		if e.conf.Save == nil || e.gone || e.Removed() {
			continue
		}
		if saved, ok := e.save(); ok {
			all = append(all, saved)
			live = true
		}
	}
	return all, live
}

// NewEntity makes an entity of conf in no region yet: Add puts it in. The caller that
// keeps it, as a player does, sets it before Add: its region sees the entity only once
// told of it, so no tick of that region reads what the caller has not set. Runs: anywhere.
func (d *Dimension) NewEntity(conf EntityConfig) *Entity {
	e := &Entity{d: d, conf: conf, pos: conf.Pos, rot: conf.Rot, chunk: chunkOf(conf.Pos)}
	if conf.Viewer != nil {
		e.known = map[*Entity]known{}
	}
	return e
}

// Add puts an entity made by NewEntity in its viewer's region for a player, else in
// the region that owns its chunk. As on BDS, what is added before the chunks tick (by queued work
// or a player) or by a block's tick in the entity's own chunk ticks in that same tick; what is
// added later, by a block entity, an entity or a circuit, in the next. An entity that is not
// a player's is unloaded at once (see EntityConfig.Unloaded) if nothing else keeps its
// chunk loaded. Runs: anywhere.
func (d *Dimension) Add(e *Entity) {
	if e.conf.Viewer != nil {
		d.postViewer(e.conf.Viewer, func(r *Region) { r.addNew(e, true) })
		return
	}
	d.runAt(e.chunk, entry{add: e})
}

// AddEntity makes an entity of conf and adds it, as NewEntity then Add do. Runs: anywhere.
func (d *Dimension) AddEntity(conf EntityConfig) *Entity {
	e := d.NewEntity(conf)
	d.Add(e)
	return e
}

// Saved returns the entity's save, as its chunk would save it now; false for an entity that
// is not saved (players, and entities added without EntityConfig.Save). Runs: owner.
func (e *Entity) Saved() (chunk.Entity, bool) {
	if e.conf.Save == nil {
		return chunk.Entity{}, false
	}
	return e.save()
}

// UniqueID returns the entity's unique ID. Runs: anywhere.
func (e *Entity) UniqueID() int64 { return e.conf.UniqueID }

// RuntimeID returns the entity's runtime ID. Runs: anywhere.
func (e *Entity) RuntimeID() uint64 { return e.conf.RuntimeID }

// Owner returns the EntityConfig's Owner. Runs: anywhere.
func (e *Entity) Owner() any { return e.conf.Owner }

// Position returns where the entity is. Runs: owner.
func (e *Entity) Position() mgl32.Vec3 { return e.pos }

// Chunk returns the chunk the entity is kept and saved in. Runs: owner.
func (e *Entity) Chunk() mcdb.ChunkPos { return e.chunk }

// ActorBox returns the box set with SetActorBox, min and max corners; false when none was
// set. Runs: owner.
func (e *Entity) ActorBox() (minimum, maximum mgl32.Vec3, ok bool) {
	return e.box.lo, e.box.hi, e.box.set
}

// SetActorBox sets the box the entity's owner gives for it as an actor, min and max corners,
// for AppendActorsTouching. The owner must set it again each time that box changes, or the
// search misses the entity. Runs: owner, not in a Parallel phase other than its own Publish
// (which no search runs in).
func (e *Entity) SetActorBox(minimum, maximum mgl32.Vec3) {
	e.box = actorBox{lo: minimum, hi: maximum, set: true}
	if e.actors != nil {
		e.actors.boxes[e.slot] = e.box
	}
}

// Rotation returns the entity's rotation. Runs: owner.
func (e *Entity) Rotation() Rotation { return e.rot }

// Region returns the region the entity belongs to. Runs: owner (the
// entity's region tick, where it cannot change).
func (e *Entity) Region() *Region {
	return e.regionNow.Load()
}

// setRegion sets the region the entity belongs to. Runs: with d.mu held.
func (e *Entity) setRegion(r *Region) {
	e.region = r
	e.acts = 0 // it counts by its region's ticks
	e.regionNow.Store(r)
}

// OnGround reports whether the entity stands on the ground. Runs: owner.
func (e *Entity) OnGround() bool { return e.onGround }

// Tick returns the client tick of a player's last movement. Runs: owner.
func (e *Entity) Tick() uint64 { return e.tick }

// Apply moves the entity; the players who see it get the movement at the
// end of the tick. An entity that is not a player's stays where it is, and
// Apply returns false, if the new chunk is neither loaded here nor in a
// section another region owns. Runs: owner.
func (e *Entity) Apply(m Movement) bool {
	r := e.region
	if r == nil || !r.ticking.Load() || e.gone {
		return false
	}
	c := chunkOf(m.Pos)
	if e.conf.TickAnywhere && e.conf.Viewer == nil && m.Pos != e.pos {
		r.reachAhead(e.pos, m.Pos)
	}
	if c != e.chunk && e.conf.Viewer == nil && !r.canEnter(c) {
		return false
	}
	if m.Pos != e.pos {
		e.past.keep(e.pos, r.CurrentTick())
	}
	if m.Pos != e.pos || m.Rot != e.rot || m.OnGround != e.onGround {
		e.moved = true
	}
	e.pos, e.rot, e.onGround, e.tick = m.Pos, m.Rot, m.OnGround, m.Tick
	switch {
	case c == e.chunk:
		if e.stray {
			e.stray = false
			r.dropStray(e)
		}
	case !m.Teleport && r.simulating && !r.entityTicks(e):
		if !e.stray {
			e.stray, e.strayAt = true, r.d.sched.checks.Load()
			r.strays = append(r.strays, e)
		}
	case e.conf.Viewer != nil || !r.listsHeld:
		r.changeChunk(e, c)
	case !e.crossing:
		if e.stray {
			r.dropStray(e)
			e.stray = false
		}
		e.crossing = true
		r.crossing = append(r.crossing, e)
	}
	return true
}

// settleCrossings puts the entities that moved to another chunk since it last ran in the lists
// of that chunk, the oldest first, and lets later ones change lists at once. As on BDS, an entity other than a player's changes chunk
// lists only after the chunks and entities ticked, so each ticks once: whoever looks for entities by chunk during them (a
// projectile's flight) still finds it in the chunk it left, and not in the one it stands in.
// Runs: after the entities' ticks.
func (r *Region) settleCrossings() {
	r.listsHeld = false
	if len(r.crossing) == 0 {
		return
	}
	slices.SortFunc(r.crossing, byRuntimeID)
	for i, e := range r.crossing {
		r.crossing[i] = nil
		if !e.crossing || e.region != r || e.gone {
			continue
		}
		e.crossing = false
		if c := chunkOf(e.pos); c != e.chunk {
			r.changeChunk(e, c)
		}
	}
	r.crossing = r.crossing[:0]
}

// changeChunk puts e in the lists of the chunk at c instead of its own, or has it handed to
// the region that owns c at the end of the tick.
func (r *Region) changeChunk(e *Entity, c mcdb.ChunkPos) {
	if from, to := r.chunks[e.chunk], r.chunks[c]; e.conf.Save != nil && from != nil && to != nil {
		tieChunks(from, to)
	}
	if e.conf.Viewer == nil && !r.owns(c) && e.pass == nil {
		e.pass = r.leaveChunk(e)
	}
	r.unindex(e)
	e.chunk, e.stray, e.entered = c, false, 0
	r.indexChunk(e)
	if e.conf.Viewer == nil && !r.owns(c) {
		r.leaving = append(r.leaving, e)
	}
}

// settleStrays puts the stray entities whose wait is over in the chunk they stand in. As on
// BDS, an entity changes chunk from its own tick, so one something else moved (a piston
// pulling it, say) out of a loaded chunk that does not tick stays in that chunk: it does not
// tick, is saved there and is shown to whoever sees that chunk, wherever it stands. It goes
// to its own chunk once the old one ticks, or after the next check of every entity's chunk
// in the world (Dimension.CheckEntityChunks). Runs at the end of the tick, so it ticks and
// is shown from the next.
func (r *Region) settleStrays() {
	if len(r.strays) == 0 {
		return
	}
	checks := r.d.sched.checks.Load()
	for i := 0; i < len(r.strays); {
		e := r.strays[i]
		c := chunkOf(e.pos)
		if e.strayAt == checks && !r.entityTicks(e) || !r.canEnter(c) {
			i++
			continue
		}
		r.changeChunk(e, c) // takes e out of strays
	}
}

// CheckEntityChunks has every entity kept in a chunk its position has left go to the chunk
// it stands in at the end of this tick, in every dimension (Region.settleStrays). BDS checks
// every entity's chunk in a tick where something left a position change for that world-wide
// pass to finish. Measured on BDS 1.26.70, that is: an entity being created or loaded
// (players joining too), a /tp of any entity, and each tick of a vehicle that carries a rider
// or of a minecart on a rail. Removing or killing an entity, effects, equipment, knockback,
// falling, walking, water, block entities, a player leaving and a chunk unloading do not.
// Runs: anywhere.
func (d *Dimension) CheckEntityChunks() { d.sched.checks.Add(1) }

// EntityChunkChecks is how many world-wide checks of every entity's chunk have been asked for
// (CheckEntityChunks), entities created or loaded included. Runs: anywhere.
func (d *Dimension) EntityChunkChecks() uint64 { return d.sched.checks.Load() }

// dropStray takes e out of the region's list of stray entities. It stays marked stray, for
// the region it goes to when this one splits.
func (r *Region) dropStray(e *Entity) {
	r.strays = slices.DeleteFunc(r.strays, func(o *Entity) bool { return o == e })
}

// aheadTicks is how many ticks of its movement an entity that ticks anywhere has loaded ahead
// of it (reachAhead): more than a chunk takes to load from the store, so an arrow or a wind
// charge flying out of the simulation zone never stops at a chunk that is still loading.
const aheadTicks = 20

// reachAhead reaches the chunks an entity moving from old to pos goes through in the next
// aheadTicks ticks at that speed, a sample every half chunk, and the chunks within 4 blocks
// of pos, for a burst where it lands.
func (r *Region) reachAhead(old, pos mgl32.Vec3) {
	step := pos.Sub(old)
	n := int(step.Len()*aheadTicks/8) + 1
	n = min(n, 32)
	ahead := step.Mul(aheadTicks / float32(n))
	last := mcdb.ChunkPos{math.MaxInt32, math.MaxInt32}
	for i := 1; i <= n; i++ {
		if c := chunkOf(pos.Add(ahead.Mul(float32(i)))); c != last {
			last = c
			r.reachMissing(c)
		}
	}
	for _, d := range [4][2]float32{{-4, -4}, {-4, 4}, {4, -4}, {4, 4}} {
		r.reachMissing(chunkOf(mgl32.Vec3{pos[0] + d[0], pos[1], pos[2] + d[1]}))
	}
}

// reachMissing is Reach for a chunk not loaded here.
func (r *Region) reachMissing(pos mcdb.ChunkPos) {
	if _, ok := r.chunks[pos]; !ok {
		r.Reach(pos)
	}
}

// canEnter reports whether an entity may move into the chunk at pos: it is
// loaded here, or its section belongs to another region, which checks the
// chunk when the entity arrives.
func (r *Region) canEnter(pos mcdb.ChunkPos) bool {
	if _, ok := r.chunks[pos]; ok {
		return true
	}
	if r.owns(pos) {
		return false
	}
	r.d.mu.Lock()
	_, ok := r.d.sections[r.d.sectionOf(pos)]
	r.d.mu.Unlock()
	return ok
}

// Remove removes the entity on its region's next tick; the players who see
// it are told. Runs: anywhere.
func (e *Entity) Remove() {
	e.inMu.Lock()
	e.removed = true
	e.inMu.Unlock()
}

// Removed reports whether Remove was called: the entity leaves on its region's next tick.
// Runs: anywhere.
func (e *Entity) Removed() bool {
	e.inMu.Lock()
	defer e.inMu.Unlock()
	return e.removed
}

func chunkOf(pos mgl32.Vec3) mcdb.ChunkPos {
	return ChunkPos(floor(pos[0]), floor(pos[2]))
}

func floor(f float32) int32 {
	i := int32(f)
	if f < float32(i) {
		i--
	}
	return i
}

// AddEntityNow adds an entity of conf to r at once and sends its spawn straight away to the
// players in r who would be shown it, instead of on r's next tick and visibility pass as
// [Dimension.AddEntity] does. It is for an entity that another entity points at in the same
// tick, such as a leash knot a mob is tied to: the client must know it before the
// reference arrives, as BDS sends an actor's spawn when it is added. False, and nothing
// added, when r does not hold the chunk of conf.Pos: use [Dimension.AddEntity] then.
// Runs: owner.
func (r *Region) AddEntityNow(conf EntityConfig) (*Entity, bool) {
	pos := chunkOf(conf.Pos)
	if _, ok := r.chunks[pos]; !ok {
		return nil, false
	}
	e := &Entity{d: r.d, conf: conf, pos: conf.Pos, rot: conf.Rot, chunk: pos}
	r.addNew(e, true)
	if conf.Save != nil {
		r.touch(r.chunks[pos])
	}
	return e, true
}

// addNew takes an entity new to the world into the region, which lets every stray one go to
// its own chunk (settleStrays). show has the players near it see it before it ticks.
func (r *Region) addNew(e *Entity, show bool) {
	r.d.CheckEntityChunks()
	r.addEntity(e)
	if e.conf.Added != nil && !e.gone {
		e.conf.Added(e)
	}
	if show && e.conf.Viewer == nil && !e.gone {
		r.showNew(e)
	}
}

// showNew shows an entity new to the world to the players in range at once, not at the tick's
// end, for one added before the chunks tick: it ticks before that, and on BDS 1.26.70 such an
// entity is first seen where it starts (a summoned mob, a thrown snowball), but one a block's tick
// adds is first seen where its first tick took it (a dispenser's egg, falling sand).
func (r *Region) showNew(e *Entity) {
	r2 := r.d.entityView.Load()
	for _, p := range r.players {
		dx, dz := e.chunk[0]-p.chunk[0], e.chunk[1]-p.chunk[1]
		if dx*dx+dz*dz > r2 || !p.MaySee(e) || e.conf.VisibleTo != nil && !e.conf.VisibleTo(p) {
			continue
		}
		if _, ok := p.known[e]; ok {
			continue
		}
		p.known[e] = known{id: e.conf.UniqueID}
		for _, pk := range r.spawnPacketsFor(e, p) {
			p.conf.Viewer.sendEntity(pk)
		}
	}
}

// takeAdds puts the entities waiting to join the region in it without waiting for its next
// drain, so they tick this tick: those of the chunk at pos, or of every chunk if all is set. An
// entity whose chunk is not loaded, or has other work queued before it, waits for the drain. Work
// queued before the chunk's turn to tick does not hold up what its blocks add: that is something
// else, a command's or a plugin's, and must not make a block's entity a tick late. Runs: owner, while nothing goes through the entity lists.
func (r *Region) takeAdds(pos mcdb.ChunkPos, all bool) {
	if !r.addsWait.Load() {
		return
	}
	r.inMu.Lock()
	kept, waits := r.in[:0], false
	turn := r.chunkTurn.Load()
	for _, q := range r.in {
		if q.add != nil && (all || q.pos == pos) && r.chunks[q.pos] != nil && !queuedAt(kept, q.pos, !all && q.turn == turn, turn) {
			r.adding = append(r.adding, q.add)
			if q.pass != nil {
				// Its chunk has loaded since.
				g := r.chunks[q.pos].tieGroup()
				g.passages = append(g.passages, q.pass)
			}
			continue
		}
		waits = waits || q.add != nil
		kept = append(kept, q)
	}
	clear(r.in[len(kept):])
	r.in = kept
	r.addsWait.Store(waits)
	r.inMu.Unlock()
	for i, e := range r.adding {
		r.adding[i] = nil
		r.addNew(e, all)
	}
	r.adding = r.adding[:0]
}

// queuedAt reports whether list holds work at the chunk at pos, only what was queued in the chunk
// turn given if inTurn is set.
func queuedAt(list []entry, pos mcdb.ChunkPos, inTurn bool, turn uint64) bool {
	for i := range list {
		if list[i].at && list[i].pos == pos && (!inTurn || list[i].turn == turn) {
			return true
		}
	}
	return false
}

// addEntity takes an entity into the region.
func (r *Region) addEntity(e *Entity) {
	if e.gone {
		return
	}
	r.d.mu.Lock()
	e.setRegion(r)
	r.d.mu.Unlock()
	r.d.sched.takeSlots(e)
	r.insertEntity(e)
}

// insertEntity puts e in the region's lists, which stay ordered by runtime
// ID so every pass runs in a fixed order.
func (r *Region) insertEntity(e *Entity) {
	i, _ := slices.BinarySearchFunc(r.entities, e, byRuntimeID)
	r.entities = slices.Insert(r.entities, i, e)
	r.d.roll.add(e)
	r.indexChunk(e)
	if e.stray {
		r.strays = append(r.strays, e)
	}
	if e.known != nil {
		j, _ := slices.BinarySearchFunc(r.players, e, byRuntimeID)
		r.players = slices.Insert(r.players, j, e)
	}
}

// syncPlayers rebuilds players from entities, after entities were taken out of it.
func (r *Region) syncPlayers() {
	clear(r.players)
	r.players = r.players[:0]
	for _, e := range r.entities {
		if e.known != nil {
			r.players = append(r.players, e)
		}
	}
}

func byRuntimeID(a, b *Entity) int { return cmp.Compare(a.conf.RuntimeID, b.conf.RuntimeID) }

// unindex takes e out of the chunk index.
func (r *Region) unindex(e *Entity) {
	dropFrom(r.byChunk, e.chunk, e)
	if e.conf.Actor {
		r.dropActor(e)
	}
	if e.stray {
		r.dropStray(e)
	}
}

// actorList is a chunk's actors in order, with each one's box (SetActorBox) kept beside it
// in one flat slice, so a search reads boxes without visiting the entities.
type actorList struct {
	ents  []*Entity
	boxes []actorBox
}

// actorBox is an actor's box as its owner set it; set is false until it has.
type actorBox struct {
	lo, hi mgl32.Vec3
	set    bool
}

// misses reports that b is set and does not overlap minimum to maximum, edges touching
// not counted.
func (b *actorBox) misses(minimum, maximum mgl32.Vec3) bool {
	return b.set && (b.lo[0] >= maximum[0] || b.hi[0] <= minimum[0] || b.lo[1] >= maximum[1] || b.hi[1] <= minimum[1] ||
		b.lo[2] >= maximum[2] || b.hi[2] <= minimum[2])
}

// addActor puts e in its chunk's actor list, in the order they came into the chunk.
func (r *Region) addActor(e *Entity) {
	l := r.actorsByChunk[e.chunk]
	if l == nil {
		l = &actorList{}
		r.actorsByChunk[e.chunk] = l
	}
	i := entrySlot(l.ents, e)
	l.ents = slices.Insert(l.ents, i, e)
	l.boxes = slices.Insert(l.boxes, i, e.box)
	e.actors = l
	for j := i; j < len(l.ents); j++ {
		l.ents[j].slot = j
	}
}

// entrySlot is where e goes in a chunk's list, which is ordered by when each came into the
// chunk: at the end, unless it was in the chunk already and only its region changed.
func entrySlot(list []*Entity, e *Entity) int {
	i := len(list)
	for i > 0 && list[i-1].entered > e.entered {
		i--
	}
	return i
}

// dropActor takes e out of its chunk's actor list, keeping the others' order, and deletes
// the list once empty.
func (r *Region) dropActor(e *Entity) {
	l := e.actors
	if l == nil {
		return
	}
	i := e.slot
	l.ents = slices.Delete(l.ents, i, i+1)
	l.boxes = slices.Delete(l.boxes, i, i+1)
	for j := i; j < len(l.ents); j++ {
		l.ents[j].slot = j
	}
	e.actors = nil
	if len(l.ents) == 0 && r.actorsByChunk[e.chunk] == l {
		delete(r.actorsByChunk, e.chunk)
	}
}

// indexChunk puts e in the lists of its chunk: last, or where it was when its chunk went to
// another region with it, so a chunk's order never depends on how regions are laid out.
func (r *Region) indexChunk(e *Entity) {
	if e.entered == 0 {
		e.entered = r.d.sched.entries.Add(1)
	}
	list := r.byChunk[e.chunk]
	r.byChunk[e.chunk] = slices.Insert(list, entrySlot(list, e), e)
	if e.conf.Actor {
		r.addActor(e)
	}
}

// dropFrom takes e out of the chunk's list in lists, deleting the chunk's entry when that
// empties it.
func dropFrom(lists map[mcdb.ChunkPos][]*Entity, pos mcdb.ChunkPos, e *Entity) {
	list := slices.DeleteFunc(lists[pos], func(o *Entity) bool { return o == e })
	if len(list) == 0 {
		delete(lists, pos)
		return
	}
	lists[pos] = list
}

// handOff gives the entities that moved into another region's section this
// tick to that region, for its next tick. The players here who saw them
// lose them in the next visibility pass. Runs at the end of the tick.
func (r *Region) handOff() {
	r.settleCrossings()
	r.settleStrays()
	for i, e := range r.leaving {
		r.leaving[i] = nil
		if e.gone || e.region != r || r.owns(e.chunk) {
			continue
		}
		r.unindex(e)
		r.entities = slices.DeleteFunc(r.entities, func(o *Entity) bool { return o == e })
		if e.known != nil {
			r.syncPlayers()
		}
		r.d.mu.Lock()
		e.setRegion(nil)
		r.d.mu.Unlock()
		if !r.d.postAt(e.chunk, func(o *Region) { o.arriveEntity(e) }) {
			unload(e)
		}
	}
	r.leaving = r.leaving[:0]
	if r.reshaped {
		r.saveAllTied()
	}
}

// arriveEntity takes an entity handed over by another region. The region it left cannot see
// whether the chunk is loaded here, and no chunk holds the entity meanwhile, so one that comes
// before its chunk waits for it: unloading it would lose it from the saved world.
func (r *Region) arriveEntity(e *Entity) {
	if !r.owns(e.chunk) {
		// The section went to another region on the way.
		if !r.d.postAt(e.chunk, func(o *Region) { o.arriveEntity(e) }) {
			unload(e)
		}
		return
	}
	r.runAt(e.chunk, func(o *Region) {
		o.addEntity(e)
		o.arrived(e.chunk, e.pass)
		e.pass = nil
	})
}

// nearGlobal reports whether the chunk at pos, or one next to it, holds one of the region's
// entities that ticks anywhere (a global one, such as a player's thrown pearl) and is no player.
// Runs: owner.
func (r *Region) nearGlobal(pos mcdb.ChunkPos) bool {
	for dx := int32(-1); dx <= 1; dx++ {
		for dz := int32(-1); dz <= 1; dz++ {
			for _, e := range r.byChunk[mcdb.ChunkPos{pos[0] + dx, pos[1] + dz}] {
				if e.conf.TickAnywhere && e.conf.Viewer == nil && !e.gone {
					return true
				}
			}
		}
	}
	return false
}

// unloadChunkEntities unloads the entities of a chunk that unloads, except
// players', which go with their viewers.
func (r *Region) unloadChunkEntities(pos mcdb.ChunkPos) {
	var out []*Entity
	for _, e := range r.byChunk[pos] {
		if e.conf.Viewer == nil {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		return
	}
	r.entities = slices.DeleteFunc(r.entities, func(e *Entity) bool { return slices.Contains(out, e) })
	r.syncPlayers()
	for _, e := range out {
		r.removeEntity(e)
		r.d.mu.Lock()
		e.setRegion(nil)
		r.d.mu.Unlock()
		unload(e)
	}
}

// unload ends an entity that is in no region's lists any more.
func unload(e *Entity) {
	e.gone = true
	if e.pass != nil {
		e.d.saves.abandon(e.pass)
		e.pass = nil
	}
	e.d.sched.giveSlots(e)
	e.d.roll.drop(e)
	e.inMu.Lock()
	e.unloaded = true
	todo := e.todo
	e.todo = nil
	e.inMu.Unlock()
	for _, fn := range todo {
		e.d.doAt(e.chunk, e.conf.UniqueID, fn, findTries)
	}
	if e.conf.Unloaded != nil {
		e.conf.Unloaded(e)
	}
}

// tickPlayers runs the players' ticks and the packets they queued, before the chunks tick,
// as BDS handles packets before its level tick, in runtime ID order.
func (r *Region) tickPlayers() {
	r.runTodo()
	r.sweepRemoved()
	r.thinkers = r.thinkers[:0]
	for _, e := range r.players {
		r.addThinker(e)
	}
	r.runThinkers()
	// Input may move entities, never add or remove them.
	for _, e := range r.players {
		if e.conf.Input != nil {
			r.source.e = e
			e.conf.Input(e)
			if r.addsNew.Load() {
				r.tieAdds()
			}
		}
	}
	r.source.e = nil
}

// markActors has the entities of the chunk at pos tick this tick, as its own tick does on
// BDS before its block entities: players and those with TickAnywhere are not the chunk's to
// tick. The order they are marked in is the order they fly in (actInOrder).
func (r *Region) markActors(pos mcdb.ChunkPos) {
	for _, e := range r.byChunk[pos] {
		if e.conf.Viewer == nil && !e.conf.TickAnywhere {
			r.act(e)
		}
	}
}

// act has e tick this tick, and fly after the entities it was called for before.
func (r *Region) act(e *Entity) {
	e.acts = r.ticks
	if e.conf.Flight != nil {
		r.flying = append(r.flying, e)
	}
}

// tickActors runs every other entity's tick after the chunks' block ticks and block
// entities, as BDS ticks actors after its chunks: a piston's push this tick is seen by
// what it pushed in the same tick. While the world's ticks are frozen only the entities
// kept ticking (what a player rides) run.
func (r *Region) tickActors() {
	r.sweepRemoved()
	r.thinkers = r.thinkers[:0]
	flying := len(r.flying)
	for _, e := range r.entities {
		if e.conf.Viewer != nil {
			continue
		}
		if r.simulating && e.conf.TickAnywhere || !r.simulating && e.keepTick == r.ticks {
			r.act(e)
		}
		if e.acts == r.ticks {
			r.addThinker(e)
		}
	}
	// Those that tick anywhere fly the newest first, the other way round from a chunk's:
	// measured on BDS 1.26.70 with a pearl and a wind charge a player threw.
	slices.Reverse(r.flying[flying:])
	ticked := int64(len(r.players))
	for _, e := range r.entities {
		if e.acts == r.ticks && e.conf.Viewer == nil {
			ticked++
		}
	}
	r.countTicked(ticked)
	r.runThinkers()
	r.actInOrder()
}

// addThinker puts e in thinkers if it has anything to run before its Input.
func (r *Region) addThinker(e *Entity) {
	if e.conf.Physics != nil || e.conf.Publish != nil || e.conf.Serial != nil || e.conf.Think != nil {
		r.thinkers = append(r.thinkers, e)
	}
}

// actInOrder runs the Input of the entities that tick this tick, the newest in the world first
// whichever chunk they are in, then the Flight of those that have one, in the order they were
// marked in: chunk by chunk, and in a chunk the first to come into it first. Both measured on BDS
// 1.26.70 (helix-bedrock/helix#63).
func (r *Region) actInOrder() {
	// Neither adds or removes entities, and one that moves changes chunk later
	// (settleCrossings).
	for i := len(r.entities) - 1; i >= 0; i-- {
		if e := r.entities[i]; e.acts == r.ticks && e.conf.Input != nil && e.conf.Viewer == nil {
			r.source.e = e
			e.conf.Input(e)
			if r.addsNew.Load() {
				r.tieAdds()
			}
		}
	}
	r.source.e = nil
	r.flightOrder()
	for _, e := range r.flying {
		if !e.gone {
			r.source.e = e
			e.conf.Flight(e)
			if r.addsNew.Load() {
				r.tieAdds()
			}
		}
	}
	r.source.e = nil
	clear(r.flying)
	r.flying = r.flying[:0]
}

// OnEntityRemoved sets what is told of every entity of the dimension removed for good (Remove,
// a death), after its own Removed, on its region's tick; not of one whose chunk unloads.
// Nil tells nothing. Runs: anywhere.
func (d *Dimension) OnEntityRemoved(fn func(e *Entity)) {
	if fn == nil {
		d.entityRemoved.Store(nil)
		return
	}
	d.entityRemoved.Store(&fn)
}

// sweepRemoved drops the entities removed since it last ran.
func (r *Region) sweepRemoved() {
	removed := false
	// The newest gives its places in the world's lists back first, so the oldest's are reused
	// first: measured on BDS 1.26.70 with a /kill of two projectiles (helix-bedrock/helix#63).
	for i := len(r.entities) - 1; i >= 0; i-- {
		e := r.entities[i]
		e.inMu.Lock()
		if e.removed {
			removed = true
			r.d.sched.giveSlots(e)
		}
		e.inMu.Unlock()
	}
	if !removed {
		return
	}
	r.entities = slices.DeleteFunc(r.entities, func(e *Entity) bool {
		e.inMu.Lock()
		rem := e.removed
		e.inMu.Unlock()
		if rem {
			r.removeEntity(e)
			r.d.roll.drop(e)
			if e.conf.Removed != nil {
				r.source.e = e
				e.conf.Removed(e)
				r.acted()
			}
			if fn := r.d.entityRemoved.Load(); fn != nil {
				(*fn)(e)
			}
			// Whoever still holds the entity sees it in no region from here on: a check that
			// it is in the region asking cannot let anything reach an entity whose owner has
			// already let go of it (a player that left saves while this tick goes on).
			r.d.mu.Lock()
			e.setRegion(nil)
			r.d.mu.Unlock()
		}
		return rem
	})
	r.syncPlayers()
}

// KeepTicking makes e tick in this region tick even though the world's ticks are frozen
// (Scheduler.Freeze): for what a player rides, so vehicles stay usable. It lasts for this
// tick only, and must be called before the entities tick: from a player's own tick. Runs:
// owner.
func (r *Region) KeepTicking(e *Entity) {
	if e != nil {
		e.keepTick = r.ticks
	}
}

// stillEntities tells the viewers of every entity that stopped ticking with the world's
// ticks that it has no motion, so clients do not let it drift on while it stands still.
// Runs when a region's simulation stops, after its players ticked.
func (r *Region) stillEntities() {
	for _, e := range r.entities {
		if e.conf.Viewer == nil && e.keepTick != r.ticks {
			e.Send(&packet.SetActorMotion{EntityRuntimeID: e.RuntimeID(), Tick: e.tick})
		}
	}
}

// entityTicks reports whether e ticks this tick: a player's entity always, any other while
// its chunk ticked last tick (BDS ticks actors only in ticking chunks) or with TickAnywhere.
func (r *Region) entityTicks(e *Entity) bool {
	if e.conf.Viewer != nil || e.conf.TickAnywhere {
		return true
	}
	recent, _ := r.ChunkTicked(e.chunk)
	return recent
}

// runThinkers runs the thinking entities' Physics, Publish, Serial and Think, each phase
// over all of them before the next starts.
func (r *Region) runThinkers() {
	if len(r.thinkers) == 0 {
		return
	}
	if r.thinkFn == nil {
		r.physicsFn, r.publishFn, r.thinkFn = r.physics, r.publish, r.think
	}
	n := len(r.thinkers)
	r.Parallel(n, r.physicsFn)
	r.Parallel(n, r.publishFn)
	r.runSerial()
	r.Parallel(n, r.thinkFn)
	clear(r.thinkers)
}

// runSerial runs the thinking entities' Serial one at a time, newest first: the region
// keeps entities by runtime ID, which grows with each new entity, and BDS's systems visit
// the newest actor first.
func (r *Region) runSerial() {
	for i := len(r.thinkers) - 1; i >= 0; i-- {
		if e := r.thinkers[i]; e.conf.Serial != nil {
			r.source.e = e
			e.conf.Serial(e)
			if r.addsNew.Load() {
				r.tieAdds()
			}
		}
	}
	r.source.e = nil
}

// physics runs the Physics of the i-th thinking entity.
func (r *Region) physics(i int) {
	if e := r.thinkers[i]; e.conf.Physics != nil {
		e.conf.Physics(e)
	}
}

// publish runs the Publish of the i-th thinking entity.
func (r *Region) publish(i int) {
	if e := r.thinkers[i]; e.conf.Publish != nil {
		e.conf.Publish(e)
	}
}

// think runs the Think of the i-th thinking entity.
func (r *Region) think(i int) {
	if e := r.thinkers[i]; e.conf.Think != nil {
		e.conf.Think(e)
	}
}

// removeEntity takes e out of the world and tells the players who see it.
func (r *Region) removeEntity(e *Entity) {
	e.gone = true
	r.d.sched.giveSlots(e)
	r.unindex(e)
	pk := &packet.RemoveActor{EntityUniqueID: e.conf.UniqueID}
	for _, p := range r.players {
		if _, ok := p.known[e]; ok {
			delete(p.known, e)
			p.conf.Viewer.sendEntity(pk)
		}
	}
	for _, k := range e.known {
		e.forgot = append(e.forgot, k.id)
	}
	clear(e.known)
}

// Forgotten returns the unique IDs of the entities the player e was still shown when it was
// taken out of its region, and forgets them. A player moving to another dimension removes
// them from its client after the dimension change, as BDS does: the client keeps an actor
// until told it is gone, so one left there (the ender dragon) would stay drawn in the new
// dimension. Runs: after e left its region, by its owner.
func (e *Entity) Forgotten() []int64 {
	ids := e.forgot
	e.forgot = nil
	return ids
}

// updateVisibility shows each player the entities that came into its disc
// and removes those that left it, as BDS does every tick.
func (r *Region) updateVisibility() {
	r2 := r.d.entityView.Load()
	n := int32(0)
	for (n+1)*(n+1) <= r2 {
		n++
	}
	r.visR2, r.visN = r2, n
	r.collectSeers()
	if r.visFn == nil {
		r.visFn = r.visibility
	}
	// Each player's scan only changes what that player knows and sends to that player, so a
	// crowded region scans its players on several cores.
	r.Parallel(len(r.seers), r.visFn)
	clear(r.seers)
}

// collectSeers lists the players in the region (the entities that are shown others).
func (r *Region) collectSeers() {
	r.seers = r.seers[:0]
	for _, p := range r.entities {
		if p.known != nil {
			r.seers = append(r.seers, p)
		}
	}
}

// visibility is one player's part of updateVisibility. VisibleTo, StaySeen, Spawn and SpawnFor
// run here, maybe for several players at once.
func (r *Region) visibility(i int) {
	p, r2, n := r.seers[i], r.visR2, r.visN
	for dx := -n; dx <= n; dx++ {
		for dz := -n; dz <= n; dz++ {
			if dx*dx+dz*dz > r2 {
				continue
			}
			for _, o := range r.byChunk[mcdb.ChunkPos{p.chunk[0] + dx, p.chunk[1] + dz}] {
				if o == p || !p.MaySee(o) || o.conf.VisibleTo != nil && !o.conf.VisibleTo(p) {
					continue
				}
				if k, ok := p.known[o]; ok {
					k.seen = true
					p.known[o] = k
					continue
				}
				p.known[o] = known{id: o.conf.UniqueID, seen: true}
				for _, pk := range r.spawnPacketsFor(o, p) {
					p.conf.Viewer.sendEntity(pk)
				}
			}
		}
	}
	for o, k := range p.known {
		if !k.seen {
			if o.conf.StaySeen != nil && o.region == r && p.MaySee(o) && o.conf.StaySeen(p) {
				continue
			}
			delete(p.known, o)
			p.conf.Viewer.sendEntity(&packet.RemoveActor{EntityUniqueID: k.id})
			continue
		}
		k.seen = false
		p.known[o] = k
	}
}

// spawnPacketsFor returns the packets that show o to the player p: its own if
// it has SpawnFor, else the ones shared by every player.
func (r *Region) spawnPacketsFor(o, p *Entity) []packet.Packet {
	if o.conf.SpawnFor != nil {
		return o.conf.SpawnFor(p)
	}
	return r.spawnPackets(o)
}

// spawnPackets returns o's spawn packets, built once per tick of the region.
func (r *Region) spawnPackets(o *Entity) []packet.Packet {
	if o.conf.Spawn == nil {
		return nil
	}
	o.spawnMu.Lock()
	defer o.spawnMu.Unlock()
	if o.spawn == nil || o.spawnIn != r || o.spawnTick != r.ticks {
		o.spawn, o.spawnIn, o.spawnTick = o.conf.Spawn(o), r, r.ticks
	}
	return o.spawn
}

// sendMovement sends each entity that moved this tick to the players who
// see it: one packet per entity, shared by all of them.
func (r *Region) sendMovement() {
	// The moves are built in runtime ID order on the region's goroutine; what they send is
	// kept in one ordered list, then every player takes its share of it, in parallel when
	// the region is crowded. Each player gets the same packets in the same order as when
	// sent one by one.
	r.fanout = true
	for _, e := range r.entities {
		if !e.moved {
			continue
		}
		e.moved = false
		if e.conf.Move == nil {
			continue
		}
		if pk := e.conf.Move(e); pk != nil {
			r.outbox = append(r.outbox, outItem{from: e, pk: pk})
		}
	}
	r.fanout = false
	if len(r.outbox) == 0 {
		return
	}
	r.collectSeers()
	r.encodeOutbox()
	if r.fanFn == nil {
		r.fanFn = r.fanOut
	}
	r.Parallel(len(r.seers), r.fanFn)
	clear(r.seers)
	clear(r.outbox)
	r.outbox = r.outbox[:0]
}

// encodeOutbox encodes each packet meant for more than one player once, so the fan-out
// hands every player the same bytes instead of encoding a packet per player: with 400
// players in view that is 400 encodes of each move saved, and no allocation.
func (r *Region) encodeOutbox() {
	if r.raw == nil {
		r.raw = packet.NewRawWriter(r.d.conf.ShieldID)
	}
	r.rawArena, r.rawEnds = r.rawArena[:0], r.rawEnds[:0]
	for _, it := range r.outbox {
		if it.to == nil {
			if arena, err := r.raw.Append(r.rawArena, it.pk); err == nil {
				r.rawArena = arena
			}
		}
		r.rawEnds = append(r.rawEnds, len(r.rawArena))
	}
	// The views are taken once the arena stops growing.
	start := 0
	for i, end := range r.rawEnds {
		if end > start {
			r.outbox[i].raw = r.rawArena[start:end:end]
		}
		start = end
	}
}

// fanOut sends one player the movement phase's packets meant for it.
func (r *Region) fanOut(i int) {
	p := r.seers[i]
	for _, it := range r.outbox {
		if it.to != nil {
			if it.to == p {
				p.conf.Viewer.sendEntity(it.pk)
			}
			continue
		}
		if _, ok := p.known[it.from]; ok {
			p.conf.Viewer.sendEntityRaw(it.pk, it.raw)
		}
	}
}

// AppendEntities appends every entity in this region to dst, so a caller reusing dst
// allocates nothing. Runs: owner.
func (r *Region) AppendEntities(dst []*Entity) []*Entity { return append(dst, r.entities...) }

// AppendPlayers appends the players' entities in this region (those with a Viewer) to dst,
// in runtime ID order, without walking the region's other entities. Runs: owner, or a
// phase that runs entities in parallel (the list changes only between phases).
func (r *Region) AppendPlayers(dst []*Entity) []*Entity { return append(dst, r.players...) }

// AppendEntitiesIn appends the entities in this region standing in the chunks
// the area touches to dst, so a caller reusing dst allocates nothing. The
// caller checks positions. Runs: owner, or a phase that runs entities in parallel
// (entities are added and change chunks only in serial phases).
func (r *Region) AppendEntitiesIn(dst []*Entity, minX, minZ, maxX, maxZ float32) []*Entity {
	lo, hi := chunkOf(mgl32.Vec3{minX, 0, minZ}), chunkOf(mgl32.Vec3{maxX, 0, maxZ})
	for x := lo[0]; x <= hi[0]; x++ {
		for z := lo[1]; z <= hi[1]; z++ {
			dst = append(dst, r.byChunk[mcdb.ChunkPos{x, z}]...)
		}
	}
	return dst
}

// AppendActorsTouching is AppendActorsIn for the chunks under minimum to maximum widened by
// grow on x and z, leaving out the actors whose box (SetActorBox) misses minimum to maximum,
// in the same order. An actor with no box set is always kept. Searches in crowds (mobs
// pushing each other) then never ask the owners of the many actors far off. Runs: owner,
// or a phase that runs entities in parallel.
func (r *Region) AppendActorsTouching(dst []*Entity, minimum, maximum mgl32.Vec3, grow float32) []*Entity {
	lo := chunkOf(mgl32.Vec3{minimum[0] - grow, 0, minimum[2] - grow})
	hi := chunkOf(mgl32.Vec3{maximum[0] + grow, 0, maximum[2] + grow})
	for x := lo[0]; x <= hi[0]; x++ {
		for z := lo[1]; z <= hi[1]; z++ {
			l := r.actorsByChunk[mcdb.ChunkPos{x, z}]
			if l == nil {
				continue
			}
			for i := range l.boxes {
				if !l.boxes[i].misses(minimum, maximum) {
					dst = append(dst, l.ents[i])
				}
			}
		}
	}
	return dst
}

// AppendActorsIn is AppendEntitiesIn for the entities added with EntityConfig.Actor alone,
// in the same order, so a search for living things near thousands of items or clouds
// walks only the living. Runs: owner, or a phase that runs entities in parallel.
func (r *Region) AppendActorsIn(dst []*Entity, minX, minZ, maxX, maxZ float32) []*Entity {
	lo, hi := chunkOf(mgl32.Vec3{minX, 0, minZ}), chunkOf(mgl32.Vec3{maxX, 0, maxZ})
	for x := lo[0]; x <= hi[0]; x++ {
		for z := lo[1]; z <= hi[1]; z++ {
			if l := r.actorsByChunk[mcdb.ChunkPos{x, z}]; l != nil {
				dst = append(dst, l.ents...)
			}
		}
	}
	return dst
}
