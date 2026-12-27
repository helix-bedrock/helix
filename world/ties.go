package world

import (
	"slices"
	"time"

	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// Items go from one place to another in many ways: a player clicks a jukebox, throws a stack or
// picks one up, a hopper fills a chest over the chunk border, a piston carries a barrel there, a
// dropped item drifts into the next chunk. Whatever moves them, a stopped server must find
// each on one side only, so the two sides are saved together. The region knows who acts at any
// moment (tieSource): a player, another entity or a chunk's block tick. Everything it changes
// meanwhile is tied to it: its chunk, or the player itself. The first save of one of them takes
// all it is tied to along, as it is at that moment, in one commit (PlayerSaves), and the ties
// end. Until then a tie costs nothing, and a second one between the same two is no work.
// Helix's own rule, beyond BDS, which saves chunks and players at different times.

// tieGroup is the chunks and players of a region that must be saved together.
type tieGroup struct {
	chunks  []*Chunk
	players []*Entity
	// passages are the ones that begin or end in the group, twice if both.
	passages []*passage
}

// tieSource is what acts now: an entity (a player's or any other), a chunk whose blocks tick, or
// nothing (work queued from elsewhere).
type tieSource struct {
	e *Entity
	c *Chunk
}

// tieGroup returns the chunk's group, a new one if it is in none.
func (c *Chunk) tieGroup() *tieGroup {
	if c.tied == nil {
		c.tied = &tieGroup{chunks: []*Chunk{c}}
	}
	return c.tied
}

// tieGroup returns the player's group, a new one if it is in none.
func (e *Entity) tieGroup() *tieGroup {
	if e.tied == nil {
		e.tied = &tieGroup{players: []*Entity{e}}
	}
	return e.tied
}

// join makes one group of g and o.
func (g *tieGroup) join(o *tieGroup) {
	if g == o {
		return
	}
	if len(g.chunks)+len(g.players) < len(o.chunks)+len(o.players) {
		g, o = o, g
	}
	for _, c := range o.chunks {
		c.tied = g
	}
	for _, e := range o.players {
		e.tied = g
	}
	g.chunks, g.players = append(g.chunks, o.chunks...), append(g.players, o.players...)
	g.passages = append(g.passages, o.passages...)
}

// tieChunks has a and b saved together.
func tieChunks(a, b *Chunk) {
	if a != b && (a.tied == nil || a.tied != b.tied) {
		a.tieGroup().join(b.tieGroup())
	}
}

// passage is something on its way to a chunk that is not loaded, or is another region's: a thrown
// item, an item in a portal. What it left is not stored before the chunk it comes to is saved with
// it (PlayerSaves.pass): a side at a time, as the two may never be in one region.
type passage struct {
	// at is what the first of its sides to be saved is kept by, and saved the sides that are.
	// Guarded by PlayerSaves.mu.
	at    tiedNode
	saved int
	// began is when it left.
	began time.Time
	// from is the chunk an entity left, nil for what came from elsewhere. Read by its region only.
	from *Chunk
}

// passageOver is how old a passage that never ended is given up when the server stops: what it left
// is stored without it, rather than all that was tied to it since put back as far.
const passageOver = 5 * time.Minute

// source returns the group of what acts now, nil if that is nothing or not in a loaded chunk.
func (r *Region) sourceGroup() *tieGroup {
	e, c := r.source.e, r.source.c
	if e != nil {
		if e.conf.Viewer != nil {
			if e.region != r {
				return nil
			}
			return e.tieGroup()
		}
		c = r.savedIn(e)
	}
	if c == nil {
		return nil
	}
	return c.tieGroup()
}

// savedIn returns the chunk whose last save has what e holds: its own, or, for one that is on its way to
// another region this tick, the one it left. Nil if that is not loaded here.
func (r *Region) savedIn(e *Entity) *Chunk {
	if c := r.chunks[e.chunk]; c != nil {
		return c
	}
	if e.pass != nil && e.pass.from != nil && r.chunks[e.pass.from.pos] == e.pass.from {
		return e.pass.from
	}
	return nil
}

// TravelTo runs fn once the chunk at pos of to is loaded, as [Dimension.RunAt], to bring back there
// what e, which is leaving its region for good, was or held. The chunk it left and the one it comes to are saved
// together. Runs: owner of e.
func (e *Entity) TravelTo(to *Dimension, pos mcdb.ChunkPos, fn func(*Region)) {
	var p *passage
	if r := e.region; r != nil && r.d.saves == to.saves {
		p = r.leaveChunk(e)
	}
	to.RunAt(pos, func(r *Region) {
		fn(r)
		r.arrived(pos, p)
	})
}

// leaveChunk begins a passage of e out of its chunk; nil if e is not saved with one.
func (r *Region) leaveChunk(e *Entity) *passage {
	c := r.savedIn(e)
	if c == nil || e.conf.Save == nil {
		return nil
	}
	p, g := &passage{began: time.Now(), from: c}, c.tieGroup()
	g.passages = append(g.passages, p)
	return p
}

// arrived ends a passage in the chunk at pos; nil is none.
func (r *Region) arrived(pos mcdb.ChunkPos, p *passage) {
	if p == nil {
		return
	}
	if c := r.chunks[pos]; c != nil {
		g := c.tieGroup()
		g.passages = append(g.passages, p)
		return
	}
	r.d.saves.abandon(p)
}

// touch notes that items may have moved in c, by what acts now, and ties the two.
func (r *Region) touch(c *Chunk) {
	c.itemsMoved = true
	switch e := r.source.e; {
	case e == nil:
		if r.source.c != nil {
			tieChunks(r.source.c, c)
		}
	case e.region != r:
	case e.conf.Viewer != nil:
		if e.tied == nil || e.tied != c.tied {
			e.tieGroup().join(c.tieGroup())
		}
	default:
		if from := r.savedIn(e); from != nil {
			tieChunks(from, c)
		}
	}
}

// ItemsMoved notes that items went into or out of e by what acts now: an item taken up, a cart's
// slots, a player's death. The two are saved together. Whatever changes the items of an entity
// from outside its own tick calls it. Runs: owner.
func (e *Entity) ItemsMoved() {
	r := e.region
	if r == nil || r.source == (tieSource{}) || r.source.e == e {
		return
	}
	if e.conf.Viewer != nil {
		// Its chunk may not be loaded yet, as after a teleport, and has no part in it.
		if g := r.sourceGroup(); g != nil {
			g.join(e.tieGroup())
		}
		return
	}
	if c := r.savedIn(e); c != nil {
		r.touch(c)
	}
}

// ItemsMovedAt notes that what the block at pos holds, or the block itself, went elsewhere or came
// there by what acts now, for changes the region does not see as one of a block entity. Runs: owner.
func (r *Region) ItemsMovedAt(pos cube.Pos) {
	if c, ok := r.chunkAt(pos); ok {
		r.touch(c)
	}
}

// acted ends the turn of what acts now.
func (r *Region) acted() {
	r.tieAdds()
	r.source = tieSource{}
}

// tieAdds ties the entities added since it last ran, which wait to join the region, to what acts
// now: the items a player threw, or a dropper. One added from elsewhere meanwhile is tied too,
// which only saves it along.
func (r *Region) tieAdds() {
	if !r.addsNew.CompareAndSwap(true, false) {
		return
	}
	at := r.addsAt[:0]
	r.inMu.Lock()
	for i := range r.in {
		q := &r.in[i]
		if q.add == nil || q.tied {
			continue
		}
		q.tied = true
		if q.add.conf.Save == nil {
			continue
		}
		if c := r.chunks[q.pos]; c != nil {
			at = append(at, c)
		} else if g := r.sourceGroup(); g != nil {
			q.pass = &passage{began: time.Now()}
			g.passages = append(g.passages, q.pass)
		}
	}
	r.inMu.Unlock()
	for _, c := range at {
		r.touch(c)
	}
	clear(at)
	r.addsAt = at[:0]
}

// Add adds an entity made by NewEntity for what acts now: a command, a block, a player who throws an
// item. When r holds its chunk the entity is in the world once Add returns, as on BDS: the next command
// of the same tick finds it, and it ticks in this tick if its chunk has not had its turn yet. The
// players near see it at once if the chunks have not begun to tick, else at the end of the tick,
// where its first tick took it (showNew).
//
// When r does not hold the chunk, the entity goes to the region that does, as with [Dimension.Add]: it
// joins at the start of that region's next tick, and is not found before. The two are saved
// together then too, as when a player who was just teleported throws an item. Runs: owner.
func (r *Region) Add(e *Entity) {
	if e.conf.Viewer == nil && r.takesNow(e.chunk) {
		r.addNow(e, !r.listsHeld)
		return
	}
	if e.conf.Save == nil || e.conf.Viewer != nil || r.owns(e.chunk) {
		r.d.Add(e)
		return
	}
	q := entry{add: e, tied: true}
	if g := r.sourceGroup(); g != nil {
		q.pass = &passage{began: time.Now()}
		g.passages = append(g.passages, q.pass)
	}
	r.d.runAt(e.chunk, q)
}

// eachAdd calls fn for the entities that wait to join the region in the chunk at pos, but for those
// with a passage: what they left still has what they hold in its last save, and is not stored before
// a save of this chunk from after they joined.
func (r *Region) eachAdd(pos mcdb.ChunkPos, fn func(e *Entity)) {
	if !r.addsWait.Load() && len(r.run) == 0 {
		return
	}
	// What a drain has not come to yet, then what waits for the next.
	for i := range r.run {
		if q := &r.run[i]; q.add != nil && q.pass == nil && q.pos == pos {
			fn(q.add)
		}
	}
	r.inMu.Lock()
	defer r.inMu.Unlock()
	for i := range r.in {
		if q := &r.in[i]; q.add != nil && q.pass == nil && q.pos == pos {
			fn(q.add)
		}
	}
}

// joinAdds puts the entities waiting for the chunk at pos in the region before the chunk
// unloads, so they are saved with it instead of loading it again.
func (r *Region) joinAdds(pos mcdb.ChunkPos) {
	if r.listsHeld || !r.addsWait.Load() && len(r.run) == 0 {
		return
	}
	var adds []entry
	take := func(q *entry) bool {
		if q.add == nil || q.pos != pos {
			return false
		}
		adds = append(adds, *q)
		*q = entry{}
		return true
	}
	for i := range r.run {
		take(&r.run[i])
	}
	r.inMu.Lock()
	r.in = slices.DeleteFunc(r.in, func(q entry) bool { return take(&q) })
	r.inMu.Unlock()
	for _, q := range adds {
		r.addNew(q.add, false)
		r.arrived(pos, q.pass)
	}
}

// tiedWait is how long a chunk of the group still waits before it may be saved again.
func (g *tieGroup) tiedWait() int32 {
	var w int32
	for _, c := range g.chunks {
		w = max(w, c.saveWait)
	}
	return w
}

// SaveTied saves the player e now with every chunk and player it is tied to, and returns false,
// having saved nothing, if it is tied to none. Runs: owner.
func (r *Region) SaveTied(e *Entity) bool {
	r.tieAdds()
	if e.tied == nil {
		return false
	}
	r.saveTied(e.tied)
	return true
}

// saveAllTied saves every group, before the region may split between the chunks of one.
func (r *Region) saveAllTied() {
	for _, c := range r.chunks {
		if c.tied != nil {
			r.saveTied(c.tied)
		}
	}
	// Players may be tied to each other and to nothing here, as when one had another drop everything
	// where no chunk is loaded.
	for _, e := range r.players {
		if e.tied != nil {
			r.saveTied(e.tied)
		}
	}
}

// anyTied reports whether a chunk or player here is still to be saved with others.
func (r *Region) anyTied() bool {
	for _, c := range r.chunks {
		if c.tied != nil {
			return true
		}
	}
	return slices.ContainsFunc(r.players, func(e *Entity) bool { return e.tied != nil })
}

// saveTied saves a group's chunks and players as they are now, in one commit, and ends it. A
// chunk that is not saved, or that the region does not hold any more, is left out.
func (r *Region) saveTied(g *tieGroup) {
	for _, c := range g.chunks {
		c.tied = nil
	}
	for _, e := range g.players {
		e.tied = nil
	}
	saves := make([]*chunkSave, 0, len(g.chunks))
	done := false
	defer func() {
		if !done {
			// One of them panicked: the others are still to be saved.
			for _, s := range saves {
				s.c.dirty = true
			}
		}
	}()
	for _, c := range g.chunks {
		if c.discard || r.chunks[c.pos] != c {
			continue
		}
		// The save may be stored before the chunk's earlier ones, from another chunk's worker:
		// it leaves only block entities out that are stored already.
		saves = append(saves, r.snapshot(c, !c.dirty && c.stored()))
	}
	var players []mcdb.LinkedPlayer
	for _, e := range g.players {
		if e.region != r || e.conf.SavePlayer == nil {
			continue
		}
		// One without IDs cannot be saved, and must not keep the chunks from it.
		if pl, ok := e.conf.SavePlayer(e); ok && pl.IDs != (mcdb.PlayerIDs{}) {
			players = append(players, pl)
		}
	}
	done = true
	r.storeSaves(saves, players, g.passages)
}

// storeSaves has the saves and the players stored together, once the passages that begin or end in them
// are saved at both ends. The players' data must not be changed any more.
func (r *Region) storeSaves(saves []*chunkSave, players []mcdb.LinkedPlayer, passages []*passage) {
	d := r.d
	switch {
	case len(saves) == 0 && len(players) == 0:
		for _, p := range passages {
			d.saves.abandon(p)
		}
		return
	case len(saves) == 0 && len(players) == 1 && len(passages) == 0:
		if err := d.saves.StorePlayer(players[0].IDs, players[0].Data); err != nil {
			d.log.Error("save player", "ids", players[0].IDs, "err", err)
		}
		return
	case len(saves) == 1 && len(players) == 0 && len(passages) == 0:
		r.storeSave(saves[0])
		return
	}
	d.saves.tie(saves, players, passages)
	if len(saves) == 0 {
		n := tiedNode{ids: lastingIDs(players[0].IDs)}
		d.pool.do(mcdb.ChunkPos{}, prioSave, func() {
			_ = d.saves.storeTied(n) // tried again later
		})
		return
	}
	for _, s := range saves {
		s.c.saving.Add(1)
		d.pool.do(s.c.pos, prioSave, func() {
			defer s.c.saving.Add(-1)
			_ = d.saves.storeTied(tiedNode{at: s.at()}) // noted on the chunk
		})
	}
}
