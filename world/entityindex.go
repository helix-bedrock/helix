package world

import (
	"cmp"
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/world/mcdb"
)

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
	r.dropListed(e)
	if e.stray {
		r.dropStray(e)
	}
}

// actorList is one chunk's entities of a chunkIndex in order, with each one's box
// (SetActorBox) kept beside it in one flat slice, so a search reads boxes without visiting
// the entities.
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

// chunkIndex lists, per chunk, the entities of byChunk that one EntityConfig flag picks, in
// the same order, so a search for those few walks past none of the others.
type chunkIndex struct {
	lists map[mcdb.ChunkPos]*actorList
	// picks reports whether an entity belongs in the index, from its config.
	picks func(c *EntityConfig) bool
	// slot is where an entity keeps its place in this index.
	slot func(e *Entity) *listSlot
}

// listSlot is an entity's place in one chunkIndex: the list it is in and its index there,
// list nil while it is in none.
type listSlot struct {
	list *actorList
	at   int
}

// newChunkIndexes makes the region's chunk indexes, empty.
func newChunkIndexes() (actors, targets, hearers, pushed chunkIndex) {
	actors = chunkIndex{lists: map[mcdb.ChunkPos]*actorList{},
		picks: func(c *EntityConfig) bool { return c.Actor }, slot: func(e *Entity) *listSlot { return &e.actors }}
	targets = chunkIndex{lists: map[mcdb.ChunkPos]*actorList{},
		picks: func(c *EntityConfig) bool { return c.Target }, slot: func(e *Entity) *listSlot { return &e.targets }}
	hearers = chunkIndex{lists: map[mcdb.ChunkPos]*actorList{},
		picks: func(c *EntityConfig) bool { return c.Hear != nil }, slot: func(e *Entity) *listSlot { return &e.hearers }}
	pushed = chunkIndex{lists: map[mcdb.ChunkPos]*actorList{},
		picks: func(c *EntityConfig) bool { return c.Pushed }, slot: func(e *Entity) *listSlot { return &e.pushed }}
	return actors, targets, hearers, pushed
}

// indexes are the region's chunk indexes besides byChunk.
func (r *Region) indexes() [4]*chunkIndex {
	return [4]*chunkIndex{&r.actorsByChunk, &r.targetsByChunk, &r.hearersByChunk, &r.pushedByChunk}
}

// add puts e in its chunk's list, in the order they came into the chunk.
func (x *chunkIndex) add(e *Entity) {
	l := x.lists[e.chunk]
	if l == nil {
		l = &actorList{}
		x.lists[e.chunk] = l
	}
	i := entrySlot(l.ents, e)
	l.ents = slices.Insert(l.ents, i, e)
	l.boxes = slices.Insert(l.boxes, i, e.box)
	*x.slot(e) = listSlot{list: l}
	x.renumber(l, i)
}

// renumber sets the places of l's entities from i on.
func (x *chunkIndex) renumber(l *actorList, i int) {
	for j := i; j < len(l.ents); j++ {
		x.slot(l.ents[j]).at = j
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

// drop takes e out of its chunk's list, keeping the others' order, and deletes the list
// once empty.
func (x *chunkIndex) drop(e *Entity) {
	s := x.slot(e)
	l := s.list
	if l == nil {
		return
	}
	i := s.at
	l.ents = slices.Delete(l.ents, i, i+1)
	l.boxes = slices.Delete(l.boxes, i, i+1)
	x.renumber(l, i)
	*s = listSlot{}
	if len(l.ents) == 0 && x.lists[e.chunk] == l {
		delete(x.lists, e.chunk)
	}
}

// dropListed takes e out of every chunk index it is in.
func (r *Region) dropListed(e *Entity) {
	for _, x := range r.indexes() {
		x.drop(e)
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
	for _, x := range r.indexes() {
		if x.picks(&e.conf) {
			x.add(e)
		}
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
			l := r.actorsByChunk.lists[mcdb.ChunkPos{x, z}]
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
	return r.actorsByChunk.appendIn(dst, minX, minZ, maxX, maxZ)
}

// AppendTargetsIn is AppendEntitiesIn for the entities added with EntityConfig.Target alone,
// in the same order, so a flight past thousands of stuck arrows or items walks only what it
// may hit. Runs: owner, or a phase that runs entities in parallel.
func (r *Region) AppendTargetsIn(dst []*Entity, minX, minZ, maxX, maxZ float32) []*Entity {
	return r.targetsByChunk.appendIn(dst, minX, minZ, maxX, maxZ)
}

// AppendPushedIn is AppendEntitiesIn for the entities added with EntityConfig.Pushed alone, in
// the same order, so a mob's push walks only what it may push besides the actors. Runs: owner,
// or a phase that runs entities in parallel.
func (r *Region) AppendPushedIn(dst []*Entity, minX, minZ, maxX, maxZ float32) []*Entity {
	return r.pushedByChunk.appendIn(dst, minX, minZ, maxX, maxZ)
}

// appendIn appends the index's entities in the chunks the area touches to dst, chunk by
// chunk as AppendEntitiesIn does.
func (x *chunkIndex) appendIn(dst []*Entity, minX, minZ, maxX, maxZ float32) []*Entity {
	lo, hi := chunkOf(mgl32.Vec3{minX, 0, minZ}), chunkOf(mgl32.Vec3{maxX, 0, maxZ})
	for cx := lo[0]; cx <= hi[0]; cx++ {
		for cz := lo[1]; cz <= hi[1]; cz++ {
			if l := x.lists[mcdb.ChunkPos{cx, cz}]; l != nil {
				dst = append(dst, l.ents...)
			}
		}
	}
	return dst
}
