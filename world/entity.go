package world

import (
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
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
	// seen is what commands of other regions see of it, nil until its region wrote it down
	// (publishSeen). Guarded by inMu.
	seen *seenState
	// orders is what those commands asked of it, nil before the first; shared with what the entity
	// becomes when its chunk is released (Resting.orders). The pointer is guarded by inMu. ended is how
	// many of those that end it ran since the entity was last written down, which its region alone uses.
	orders *orders
	ended  int32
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
	// actTurn is when it was last marked to tick, counted over all of its region's marks
	// (Region.marks): the later it ticked, the sooner its places are given back (sweepRemoved).
	actTurn uint64
	// ownerSlot and flightSlot are its places in the world's lists of entities and of
	// projectiles, counted from 1, 0 for none (Scheduler.takeSlots).
	ownerSlot, flightSlot int32
	// fuseSlot is its place in the world's list of fuses, 0 for none (Scheduler.fuses).
	fuseSlot int32
	// entered is when the entity came into its chunk, in the world's count of such entries
	// (Scheduler.entries): its chunk's lists are ordered by it.
	entered uint64
	// box is the actor's box as its owner last set it (SetActorBox). actors, targets, hearers and
	// pushed are its places in the region's chunk indexes of actors, of projectile targets, of
	// what hears and of what mobs push; the actors' list keeps a copy of box with the others' for
	// AppendActorsTouching.
	box                              actorBox
	actors, targets, hearers, pushed listSlot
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
	// Target puts the entity in the lists [Region.AppendTargetsIn] reads: set it for every
	// kind of thing a projectile may hit, so flights skip the stuck arrows and items around
	// them. It is read when the entity is added.
	Target bool
	// Hear is told every game event of the chunks within 16 blocks of it, after the block
	// entities of its chunk that listen; it checks the distance itself (GameEventInReach). Nil
	// hears nothing. It is read when the entity is added.
	Hear func(r *Region, ev GameEvent)
	// Pushed puts the entity in the lists [Region.AppendPushedIn] reads: set it for the entities
	// that are not actors but that mobs push (projectiles with minecraft:pushable_by_entity), so
	// a mob's push skips the items and stuck arrows around it. It is read when the entity is added.
	Pushed bool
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
	// goroutine, chunk by chunk and in a chunk the first to come into it first. BDS burns
	// the fuse of TNT after the actors' ticks and moves its projectiles so, in a pass of their own after the actors' ticks, and each
	// sees the others where they are by then: those before it in this tick's order have
	// moved, those after it have not.
	Flight func(e *Entity)
	// Projectile gives it a place in the world's list of projectiles (Scheduler.flyers): BDS
	// 1.26.70 keeps there the entities whose definition has minecraft:projectile, measured with
	// gdb: snowballs, arrows and wind charges are in it, TNT, TNT carts and rockets are not.
	Projectile bool
	// Fuse runs after every entity's Input and before any Flight, in a pass of its own, for
	// the entities with a place in the world's list of fuses (Primed, Entity.Prime): BDS 1.26.70
	// burns the fuses of TNT in a system that runs before its projectiles' in every tick, and
	// walks its own list of them back to front, measured with gdb (helix-bedrock/helix#63).
	Fuse func(e *Entity)
	// Primed gives it a place in the world's list of fuses when it is added, as a primed TNT has
	// one from the start.
	Primed bool
	// Late runs after every entity of the tick has had its Input, Fuse and Flight, players' included, for what
	// BDS does in a system over all the actors that ticked: a hit of this tick counts already, whichever of the
	// two ticks first.
	Late func(e *Entity)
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
	e.forgetSpawn()
	gone := &packet.RemoveActor{EntityUniqueID: e.conf.UniqueID}
	e.EachSeer(func(p *Entity) {
		p.conf.Viewer.sendEntity(gone)
		for _, pk := range r.spawnPacketsFor(e, p) {
			p.conf.Viewer.sendEntity(pk)
		}
	})
	// The entity may change again this tick: who comes to see it then is not told of that change,
	// so the packets made here are not for them.
	e.forgetSpawn()
}

// forgetSpawn has the entity's spawn packets made anew when they are next asked for.
func (e *Entity) forgetSpawn() {
	e.spawnMu.Lock()
	e.spawn = nil
	e.spawnMu.Unlock()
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
	for _, s := range [...]*listSlot{&e.actors, &e.targets, &e.hearers, &e.pushed} {
		if s.list != nil {
			s.list.boxes[s.at] = e.box
		}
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
	e.acts, e.actTurn = 0, 0 // they count by its region's ticks and marks
	e.regionNow.Store(r)
}

// OnGround reports whether the entity stands on the ground. Runs: owner.
func (e *Entity) OnGround() bool { return e.onGround }

// Tick returns the client tick of a player's last movement. Runs: owner.
func (e *Entity) Tick() uint64 { return e.tick }

// MoveAgain asks for the entity's Move once more at the end of the next tick, also when it
// keeps still until then: its Move held back what it had to send. Runs: owner, from Move.
func (e *Entity) MoveAgain() { e.moved = true }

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

// Place is where a new entity can go: a [Dimension], from anywhere, or the [Region] that runs, whose own
// chunks take it at once. What makes entities takes a Place, so that a command's or a block's entity is
// there for whatever comes next in the same tick, as on BDS, and a plugin's or the console's still
// finds its way from any goroutine.
type Place interface {
	// NewEntity makes an entity of conf in no region yet.
	NewEntity(conf EntityConfig) *Entity
	// Add puts an entity made by NewEntity in the world.
	Add(e *Entity)
	// RunAt runs fn on the region that owns the chunk at pos.
	RunAt(pos mcdb.ChunkPos, fn func(*Region))
	// Rand is the generator for what is rolled about the entity before it is added.
	Rand() *rand.Rand
}

// NewEntity is [Dimension.NewEntity]. Runs: anywhere.
func (r *Region) NewEntity(conf EntityConfig) *Entity { return r.d.NewEntity(conf) }

// RunAt runs fn at once when r holds the chunk at pos, else as [Dimension.RunAt] does. Runs: owner.
func (r *Region) RunAt(pos mcdb.ChunkPos, fn func(*Region)) {
	if r.takesNow(pos) {
		fn(r)
		return
	}
	r.d.RunAt(pos, fn)
}

// takesNow reports that an entity can join r in the chunk at pos right now: r holds the chunk and is
// not going through its list to take the removed ones out (sweepRemoved).
func (r *Region) takesNow(pos mcdb.ChunkPos) bool {
	_, ok := r.chunks[pos]
	return ok && !r.sweeping
}

// addNow takes e into its chunk, which takes it now, and has the two saved together with what acts.
func (r *Region) addNow(e *Entity, show bool) {
	r.addNew(e, show)
	if e.conf.Save != nil {
		r.touch(r.chunks[e.chunk])
	}
}

// AddEntityNow adds an entity of conf to r at once, as [Region.Add] does, and always sends its spawn
// straight away to the players in r who would be shown it. It is for an entity that another entity points at in the same
// tick, such as a leash knot a mob is tied to: the client must know it before the
// reference arrives, as BDS sends an actor's spawn when it is added. False, and nothing
// added, when r cannot take it now, as when it does not hold the chunk of conf.Pos: use [Dimension.AddEntity] then.
// Runs: owner.
func (r *Region) AddEntityNow(conf EntityConfig) (*Entity, bool) {
	if !r.takesNow(chunkOf(conf.Pos)) {
		return nil, false
	}
	e := r.d.NewEntity(conf)
	r.addNow(e, true)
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
	gone := r.goneScratch[:0]
	for i := len(r.entities) - 1; i >= 0; i-- {
		e := r.entities[i]
		e.inMu.Lock()
		if e.removed {
			gone = append(gone, e)
		}
		e.inMu.Unlock()
	}
	if len(gone) == 0 {
		return
	}
	r.d.sched.giveBack(gone)
	clear(gone)
	r.goneScratch = gone[:0]
	r.sweeping = true
	defer func() { r.sweeping = false }()
	r.entities = slices.DeleteFunc(r.entities, func(e *Entity) bool {
		e.inMu.Lock()
		rem := e.removed
		e.inMu.Unlock()
		if rem {
			// One removed since the places went back gives its own now.
			r.d.sched.giveSlots(e)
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
			if e.pass != nil {
				// Removed the tick it set off: it comes nowhere.
				r.d.saves.abandon(e.pass)
				e.pass = nil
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

// Location is a place in a dimension and the way something there faces: a player's
// Location is its feet, its dimension and its rotation. The zero Location is in no
// dimension.
type Location struct {
	Dimension *Dimension
	Position  mgl32.Vec3
	Rotation  Rotation
}

// BlockPos is the block Position is in.
func (l Location) BlockPos() cube.Pos { return BlockAt(l.Position) }

// Direction is the unit vector the Location's rotation looks along.
func (l Location) Direction() mgl32.Vec3 { return l.Rotation.Direction() }

// Add is l moved by v, facing the same way.
func (l Location) Add(v mgl32.Vec3) Location {
	l.Position = l.Position.Add(v)
	return l
}

// Distance is how far o's position is from l's. Two Locations in different dimensions are
// infinitely far apart; one in no dimension is measured from either.
func (l Location) Distance(o Location) float32 {
	if l.Dimension != nil && o.Dimension != nil && l.Dimension != o.Dimension {
		return float32(math.Inf(1))
	}
	return l.Position.Sub(o.Position).Len()
}

// Direction is the unit vector the rotation looks along: yaw 0 faces south (+Z) and 90 west
// (-X), pitch 90 looks straight down. The head's yaw is not used.
func (r Rotation) Direction() mgl32.Vec3 { return LookVector(r.Yaw, r.Pitch) }

// LookVector is the unit vector of a yaw and a pitch in degrees, as Rotation.Direction.
func LookVector(yaw, pitch float32) mgl32.Vec3 {
	y, p := float64(yaw)*math.Pi/180, float64(pitch)*math.Pi/180
	return mgl32.Vec3{float32(-math.Sin(y) * math.Cos(p)), float32(-math.Sin(p)), float32(math.Cos(y) * math.Cos(p))}
}

// BlockAt is the block a position is in, by cube.PosAt: a coordinate past the world's 32-bit
// block coordinates names a block no chunk holds, never one near 0.
func BlockAt(v mgl32.Vec3) cube.Pos {
	return cube.PosAt(float64(v[0]), float64(v[1]), float64(v[2]))
}

// BlockCorner is the lowest corner of a block, as a position.
func BlockCorner(pos cube.Pos) mgl32.Vec3 {
	return mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])}
}
