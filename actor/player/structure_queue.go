package player

import (
	"errors"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/game/structure"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Loads of a structure that are not finished, as BDS 1.26.70 keeps them: one whose area is not
// all loaded and ticking waits, loads nothing itself, and is placed whole once something else
// (a player, a ticking area) has the area; an animated one places its share each tick. Both
// are saved with the world, so they go on after a restart.

// structureQueue holds the unfinished loads of every dimension.
type structureQueue struct {
	// waiting is how many there are, so a tick without any costs one read.
	waiting atomic.Int64
	// mu guards list. A load itself is used only by the owner of its first chunk.
	mu   sync.Mutex
	list []*queuedStructure
}

// queuedStructure is one unfinished load.
type queuedStructure struct {
	// req is what is saved of it.
	req structure.Request
	// t is the structure itself, for a load without a name; nil looks req.Name up.
	t *mcdb.StructureTemplate
	// claimed is set once its owner began to place it: no newer load takes its place then. The
	// queue's mu guards it.
	claimed bool
	// owner is StructureLoad.Owner. BDS does not save it: after a restart it is nobody.
	owner int64
	// pl is the running placement, made on its first tick, with its steps; next is the first
	// step not placed and tick how many ticks it has run.
	pl    *structurePlacement
	steps []animationStep
	next  int
	tick  int64
}

// AreaTicking reports whether r holds every chunk of the box lo..hi and each ticked in this
// tick or the one before: BDS's command area, which commands need and a structure load waits
// for. While the world's ticks are frozen nothing ticks, and loaded is enough. Runs: owner of
// r.
func AreaTicking(r *world.Region, lo, hi cube.Pos) bool {
	frozen := !r.Simulating()
	for x := lo[0] >> 4; x <= hi[0]>>4; x++ {
		for z := lo[2] >> 4; z <= hi[2]>>4; z++ {
			recent, ok := r.ChunkTicked(mcdb.ChunkPos{int32(x), int32(z)}) //nolint:gosec // block X and Z fit int32 chunks
			if !ok || !recent && !frozen {
				return false
			}
		}
	}
	return true
}

// startStructureQueue takes up the loads the world has saved. Another system's requests stay
// as they are. A load saved both waiting and running goes on as the running one.
func (s *Host) startStructureQueue() {
	st := s.structures.world
	if st == nil {
		return
	}
	for _, dim := range []mcdb.Dimension{mcdb.Overworld, mcdb.Nether, mcdb.End} {
		for _, prefix := range structure.RequestPrefixes(dim) {
			err := st.ForEachLevel(prefix, func(key string, value []byte) bool {
				req, err := structure.DecodeRequest(dim, key, value)
				switch {
				case errors.Is(err, structure.ErrOtherAction):
				case err != nil:
					s.log.Warn("saved structure load left out", "key", key, "err", err)
				default:
					if old := s.queue.takeID(req.ID); old != nil && old.req.Running != req.Running {
						s.unsaveQueued(&old.req)
					}
					s.queue.add(&queuedStructure{req: *req})
				}
				return true
			})
			if err != nil {
				s.log.Error("read saved structure loads", "err", err)
			}
		}
	}
}

// add puts a load in the queue.
func (q *structureQueue) add(l *queuedStructure) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.list = append(q.list, l)
	q.waiting.Add(1)
}

// takeID takes out the load with a record's ID and returns it, nil for none.
func (q *structureQueue) takeID(id uuid.UUID) *queuedStructure {
	q.mu.Lock()
	defer q.mu.Unlock()
	i := slices.IndexFunc(q.list, func(o *queuedStructure) bool { return o.req.ID == id })
	if i < 0 {
		return nil
	}
	o := q.list[i]
	q.list = slices.Delete(q.list, i, i+1)
	q.waiting.Add(-1)
	return o
}

// replace takes out the waiting load that l asks for again and returns it, nil for none. What it
// would place, l places over it.
func (q *structureQueue) replace(l *queuedStructure) *queuedStructure {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, o := range q.list {
		if !o.claimed && o.t == l.t && o.req.Repeats(&l.req) {
			q.list = slices.Delete(q.list, i, i+1)
			q.waiting.Add(-1)
			return o
		}
	}
	return nil
}

// claim keeps newer loads from replacing l, false if one already did. Runs: l's owner.
func (q *structureQueue) claim(l *queuedStructure) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	l.claimed = l.claimed || slices.Contains(q.list, l)
	return l.claimed
}

// at is the loads of a dimension whose first chunk is pos.
func (q *structureQueue) at(dim mcdb.Dimension, pos mcdb.ChunkPos) []*queuedStructure {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []*queuedStructure
	for _, l := range q.list {
		if lo, _ := l.req.Chunks(); l.req.Dimension == dim && lo == pos {
			out = append(out, l)
		}
	}
	return out
}

// queueStructure keeps a load for later ticks and saves it. One that already waits for the same
// is replaced, under the same record: Helix's own rule, beyond BDS, so a repeating command
// block does not fill the world save. Runs: anywhere.
func (s *Host) queueStructure(l *queuedStructure) {
	old := s.queue.replace(l)
	if old != nil {
		l.req.ID = old.req.ID
	} else {
		l.req.ID = uuid.New()
	}
	if old == nil || old.req != l.req {
		s.saveQueued(l)
	}
	s.queue.add(l)
}

// saveQueued writes a load to the world; one without a name lives in memory only.
func (s *Host) saveQueued(l *queuedStructure) {
	if s.structures.world == nil || l.req.Name == "" {
		return
	}
	raw, err := l.req.Encode()
	if err == nil {
		err = s.structures.world.StoreLevel(l.req.Key(), raw)
	}
	if err != nil {
		s.log.Error("save a structure load", "name", l.req.Name, "err", err)
	}
}

// unsaveQueued deletes a load's record.
func (s *Host) unsaveQueued(req *structure.Request) {
	if s.structures.world == nil || req.Name == "" {
		return
	}
	if err := s.structures.world.DeleteLevel(req.Key()); err != nil {
		s.log.Error("delete a structure load", "name", req.Name, "err", err)
	}
}

// dropQueued ends a load: placed, or given up.
func (s *Host) dropQueued(l *queuedStructure) {
	s.queue.mu.Lock()
	s.queue.list = slices.DeleteFunc(s.queue.list, func(o *queuedStructure) bool { return o == l })
	s.queue.mu.Unlock()
	s.queue.waiting.Add(-1)
	s.unsaveQueued(&l.req)
}

// tickStructureQueue goes on with the loads whose first chunk just ticked. Runs: owner of r.
func (s *Host) tickStructureQueue(r *world.Region, pos mcdb.ChunkPos) {
	if s.queue.waiting.Load() == 0 {
		return
	}
	for _, l := range s.queue.at(mcdb.Dimension(s.dimensionID(r.Dimension())), pos) {
		s.tickQueued(r, l)
	}
}

// tickQueued places a load whose area is ready, or a running one's share of this tick. A
// structure that is gone, or was saved again under a running load, ends it, as in BDS.
func (s *Host) tickQueued(r *world.Region, l *queuedStructure) {
	lo, hi := l.req.Chunks()
	if !AreaTicking(r, cube.Pos{int(lo[0]) << 4, 0, int(lo[1]) << 4}, cube.Pos{int(hi[0]) << 4, 0, int(hi[1]) << 4}) {
		return
	}
	if !s.queue.claim(l) {
		return
	}
	t := l.t
	if t == nil {
		var err error
		if t, err = s.Structure(l.req.Name); err != nil {
			s.log.Warn("structure load given up: the structure is gone", "name", l.req.Name, "err", err)
			s.dropQueued(l)
			return
		}
	}
	if l.pl != nil && l.pl.t != t {
		s.log.Warn("structure load given up: the structure was saved again", "name", l.req.Name)
		s.dropQueued(l)
		return
	}
	if !l.req.Animated() {
		s.newPlacement(t, l.at(), l.load()).placeAll(r)
		s.dropQueued(l)
		return
	}
	if !l.req.Running {
		// The running record is written before the waiting one goes: a stop between the two keeps
		// the load, and startStructureQueue takes the running one of both.
		waiting := l.req
		l.req.Running, l.req.QueuedAt = true, r.CurrentTick()
		s.saveQueued(l)
		s.unsaveQueued(&waiting)
	}
	if l.pl == nil {
		l.start(s.newPlacement(t, l.at(), l.load()))
	}
	l.tick++
	for l.next < len(l.steps) && l.steps[l.next].tick <= l.tick {
		l.pl.placeStep(r, l.steps[l.next])
		l.next++
	}
	if l.next >= len(l.steps) {
		l.pl.placeEntities(r)
		s.dropQueued(l)
		return
	}
	if placed := l.pl.cellsAt(l.tick); placed != l.req.Placed {
		l.req.Placed = placed
		s.saveQueued(l)
	}
}

// start readies a running load, after the cells it already placed before a restart.
func (l *queuedStructure) start(pl *structurePlacement) {
	l.pl, l.steps = pl, pl.animationSteps()
	if l.req.Placed > 0 && len(pl.cells) > 0 {
		l.tick = ceilDiv(int64(l.req.Placed)*int64(pl.o.AnimationTicks), int64(len(pl.cells)))
	}
	for l.next < len(l.steps) && l.steps[l.next].tick <= l.tick {
		l.next++
	}
}

// at is the placed box's lowest corner.
func (l *queuedStructure) at() cube.Pos {
	return cube.Pos{int(l.req.At[0]), int(l.req.At[1]), int(l.req.At[2])}
}

// load is the request as LoadStructureAt's arguments.
func (l *queuedStructure) load() StructureLoad {
	return StructureLoad{
		Name: l.req.Name, Rotation: l.req.Turn.Rotation, Mirror: l.req.Turn.Mirror,
		IncludeEntities: l.req.IncludeEntities, IncludeBlocks: l.req.IncludeBlocks, Waterlogged: l.req.Waterlogged,
		Integrity: l.req.Integrity, Seed: l.req.Seed, Owner: l.owner,
		AnimationMode: l.req.AnimationMode, AnimationTicks: int32(l.req.AnimationSeconds * ticksPerSecond),
	}
}

// request is a load as it is saved while it is not finished.
func (o *StructureLoad) request(dim mcdb.Dimension, t *mcdb.StructureTemplate, at cube.Pos) structure.Request {
	q := structure.Request{
		Dimension: dim, Size: t.Size,
		At:              [3]int32{int32(at[0]), int32(at[1]), int32(at[2])}, //nolint:gosec // block coordinates fit int32
		Turn:            structure.Turn{Rotation: o.Rotation % 4, Mirror: o.Mirror % 4},
		IncludeEntities: o.IncludeEntities, IncludeBlocks: o.IncludeBlocks, Waterlogged: o.Waterlogged,
		Integrity: o.Integrity, Seed: o.Seed,
	}
	if o.Name != "" {
		q.Name = mcdb.StructureName(o.Name)
	}
	if o.AnimationTicks > 0 {
		q.AnimationMode, q.AnimationSeconds = o.AnimationMode, float32(o.AnimationTicks)/ticksPerSecond
	}
	return q
}
