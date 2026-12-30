package world

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// PlayerSaves is the way every player's data goes to the store: a mcdb.PlayerStore that never
// loses what the store refuses (a full disk, a locked file) while the server runs, and that
// keeps chunks and players between which items moved (ties.go) together. One is
// shared by every dimension, as a player may do that in several. Helix's own rule, as for
// chunks (unsaved.go).
//
// Chunks and players saved together are tied until the store has all of them. While they are,
// neither is stored alone: every save of one takes along what it is tied to, and what
// that is tied to, each as it was last saved, in one commit where the store can
// (mcdb.LinkedStore). Safe from any goroutine.
type PlayerSaves struct {
	store mcdb.PlayerStore `image:"-"`
	log   *slog.Logger     `image:"-"`
	// paused is set while the store gets nothing (Pause).
	paused atomic.Bool `image:"-"`

	// commitMu is held while a group is stored, so none is stored twice at once or after a
	// newer one. It is taken before mu and before any storeOrder.mu.
	commitMu sync.Mutex

	// mu guards what follows.
	mu      sync.Mutex
	players map[mcdb.PlayerIDs]*keptPlayer
	chunks  map[tiedPos]*tiedChunk
	// news are the chunks being made that the store did not have (newChunk), and committing are
	// the saves the store is given at the moment.
	news       map[*newChunk]struct{}
	committing []*chunkSave
	// retries is set while a retry is due, after retryWait.
	retries   bool
	retryWait time.Duration
	closed    bool
	// closing is set once the server stops: what is still on its way does not arrive any more, so
	// what it left stays as it was last saved, unless that is too long ago (passageOver).
	closing bool
}

// keptPlayer is a player's data the store does not have yet: tied to chunks or players, or refused.
type keptPlayer struct {
	mcdb.LinkedPlayer
	// version counts the times the data was replaced; chunks and players (by their lasting IDs)
	// are those it is tied to.
	version uint64
	chunks  []tiedPos
	players []mcdb.PlayerIDs
	waits   []*passage
}

// tiedChunk is a chunk's newest save, not stored yet, and what it is tied to: chunks, and players
// by their lasting IDs.
type tiedChunk struct {
	save    *chunkSave
	players []mcdb.PlayerIDs
	chunks  []tiedPos
	// waits are the passages of which only this side is saved: until the other is, nothing it is
	// tied to is stored.
	waits []*passage
}

// tiedNode is a chunk, or a player if ids is not empty.
type tiedNode struct {
	at  tiedPos
	ids mcdb.PlayerIDs
}

// tiedPos is where a chunk is.
type tiedPos struct {
	dim mcdb.Dimension
	pos mcdb.ChunkPos
}

// chunkSave is a copy of a chunk to be stored.
type chunkSave struct {
	c   *Chunk
	col chunk.Column
	// seq orders the saves of a chunk, also over its unloading.
	seq uint64
	// whole has the store take it in one commit: items moved in it, between containers or one and
	// the ground, and a store may otherwise write its containers ahead of the rest.
	whole bool
	// ticks, randomTicks and operatorTicks are its queues until finish lists them in col.
	ticks, randomTicks, operatorTicks tickQueue
}

// errSavesClosed is a save of what is left after Close.
var errSavesClosed = errors.New("world: the player saves are closed")

// errSaveWaits is a save that waits for that of the chunk something is on its way to.
var errSaveWaits = errors.New("world: the save waits for another chunk's")

// saveSeq numbers chunk saves.
var saveSeq atomic.Uint64

// finish lists the tick queues, which takes milliseconds for long ones. Runs: who stores s,
// once.
func (s *chunkSave) finish() {
	reuse := !s.c.d.saves.paused.Load()
	if s.ticks.size() > 0 {
		s.col.ScheduledBlocks = s.ticks.save()
	}
	// Saved as one ticking queue, as BDS has it: the rest's backlog, if any, stays at its end.
	if s.operatorTicks.size() > 0 {
		s.col.ScheduledBlocks = append(s.operatorTicks.save(), s.col.ScheduledBlocks...)
	}
	if s.randomTicks.size() > 0 {
		s.col.RandomTicks = s.randomTicks.save()
	}
	s.ticks.releaseCopy(reuse)
	s.operatorTicks.releaseCopy(reuse)
	s.randomTicks.releaseCopy(reuse)
}

// at is where the save's chunk is.
func (s *chunkSave) at() tiedPos { return tiedPos{s.c.d.conf.Dim, s.c.pos} }

// takeBlockEntities gives col, which keeps the stored block entities as they are, those of an
// earlier save that never got there.
func takeBlockEntities(col, earlier *chunk.Column) {
	if col.KeepBlockEntities {
		col.BlockEntities, col.KeepBlockEntities, col.KeepBlockEntitiesAt = earlier.BlockEntities, earlier.KeepBlockEntities, earlier.KeepBlockEntitiesAt
	}
}

// NewPlayerSaves returns the saves of the players kept in store; nil keeps none of them.
func NewPlayerSaves(store mcdb.PlayerStore, log *slog.Logger) *PlayerSaves {
	if log == nil {
		log = slog.Default()
	}
	return &PlayerSaves{store: store, log: log, players: map[mcdb.PlayerIDs]*keptPlayer{}, chunks: map[tiedPos]*tiedChunk{}, news: map[*newChunk]struct{}{}}
}

// lastingIDs are the IDs a player is told apart by: the MSA ID alone where there is one, as
// the other changes with the device.
func lastingIDs(ids mcdb.PlayerIDs) mcdb.PlayerIDs {
	if ids.MsaID != "" {
		return mcdb.PlayerIDs{MsaID: ids.MsaID}
	}
	return ids
}

// LoadPlayer returns the player's newest data, also when the store does not have it yet. The
// caller owns it.
func (s *PlayerSaves) LoadPlayer(ids mcdb.PlayerIDs) (map[string]any, bool, error) {
	s.mu.Lock()
	if p := s.players[lastingIDs(ids)]; p != nil {
		data := p.Data // replaced as a whole, never changed
		s.mu.Unlock()
		return cloneCompound(data), true, nil
	}
	s.mu.Unlock()
	if s.store == nil {
		return nil, false, nil
	}
	return s.store.LoadPlayer(ids)
}

// cloneEntities returns a copy of saved entities that shares none of their data.
func cloneEntities(list []chunk.Entity) []chunk.Entity {
	out := slices.Clone(list)
	for i := range out {
		out[i].Data = cloneCompound(out[i].Data)
	}
	return out
}

// cloneCompound copies a compound with the compounds and lists in it.
func cloneCompound(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = cloneTag(v)
	}
	return out
}

func cloneTag(v any) any {
	switch v := v.(type) {
	case map[string]any:
		return cloneCompound(v)
	case []map[string]any:
		out := make([]map[string]any, len(v))
		for i, m := range v {
			out[i] = cloneCompound(m)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = cloneTag(e)
		}
		return out
	}
	return v
}

// StorePlayer saves the player's data. Data the store refuses, or that must wait for a chunk,
// is copied and kept, and stored as soon as it can be: that is not an error. The compounds and
// lists in data must not be changed later; data itself may be.
func (s *PlayerSaves) StorePlayer(ids mcdb.PlayerIDs, data map[string]any) error {
	if s.store == nil {
		return nil
	}
	if s.replace(ids, data) {
		return nil
	}
	if s.paused.Load() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.keep(ids, maps.Clone(data))
		return nil
	}
	err := s.store.StorePlayer(ids, data)
	if err == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return err
	}
	s.log.Error("save player, trying again later", "ids", ids, "err", err)
	s.keep(ids, maps.Clone(data))
	s.retryLater()
	return nil
}

// replace puts a copy of newer data in the place of what is kept of the player, and reports
// false if nothing is.
func (s *PlayerSaves) replace(ids mcdb.PlayerIDs, data map[string]any) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[lastingIDs(ids)] == nil {
		return false
	}
	s.keep(ids, maps.Clone(data))
	return true
}

// keep notes data as the player's newest. mu must be held.
func (s *PlayerSaves) keep(ids mcdb.PlayerIDs, data map[string]any) *keptPlayer {
	p := s.players[lastingIDs(ids)]
	if p == nil {
		p = &keptPlayer{}
		s.players[lastingIDs(ids)] = p
	}
	p.LinkedPlayer = mcdb.LinkedPlayer{IDs: ids, Data: data}
	p.version++
	return p
}

// tie notes the saves and the players' data as the newest and ties them all to
// each other: each to the first chunk, or player without one, which is enough. That one leaves only once what it was
// saved with is stored, so what is still there then is tied by newer saves or not at all.
func (s *PlayerSaves) tie(saves []*chunkSave, players []mcdb.LinkedPlayer, passages []*passage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sv := range saves {
		at := sv.at()
		if t := s.chunks[at]; t != nil {
			t.replace(sv)
		} else {
			s.chunks[at] = &tiedChunk{save: sv}
		}
	}
	if len(saves) == 0 {
		for _, pl := range players {
			s.keep(pl.IDs, pl.Data)
		}
		first := tiedNode{ids: lastingIDs(players[0].IDs)}
		for _, pl := range players[1:] {
			s.link(first, tiedNode{ids: lastingIDs(pl.IDs)})
		}
		s.pass(first, passages)
		return
	}
	at := saves[0].at()
	first := s.chunks[at]
	linked := make(map[tiedPos]struct{}, len(first.chunks))
	for _, o := range first.chunks {
		linked[o] = struct{}{}
	}
	for _, sv := range saves[1:] {
		o := sv.at()
		if _, had := linked[o]; !had {
			first.chunks = append(first.chunks, o)
			s.chunks[o].chunks = append(s.chunks[o].chunks, at)
		}
	}
	for _, pl := range players {
		p, ids := s.keep(pl.IDs, pl.Data), lastingIDs(pl.IDs)
		if !slices.Contains(p.chunks, at) {
			p.chunks = append(p.chunks, at)
			first.players = append(first.players, ids)
		}
	}
	s.pass(tiedNode{at: at}, passages)
}

// waitsOf is the list of the passages n waits for; nil once nothing is kept of n. mu must be held.
func (s *PlayerSaves) waitsOf(n tiedNode) *[]*passage {
	if n.ids != (mcdb.PlayerIDs{}) {
		if p := s.players[n.ids]; p != nil {
			return &p.waits
		}
		return nil
	}
	if t := s.chunks[n.at]; t != nil {
		return &t.waits
	}
	return nil
}

// pass notes that a side of each of the passages is saved, kept by n. The first makes n wait; the
// second ties the two. mu must be held.
func (s *PlayerSaves) pass(n tiedNode, passages []*passage) {
	for _, p := range passages {
		switch p.saved++; p.saved {
		case 1:
			p.at = n
			w := s.waitsOf(n)
			*w = append(*w, p)
		case 2:
			w := s.waitsOf(p.at)
			if w == nil || !slices.Contains(*w, p) {
				continue
			}
			*w = slices.DeleteFunc(*w, func(o *passage) bool { return o == p })
			s.link(p.at, n)
		}
	}
}

// link ties two that are kept. mu must be held.
func (s *PlayerSaves) link(a, b tiedNode) {
	if a.ids != (mcdb.PlayerIDs{}) && b.ids != (mcdb.PlayerIDs{}) {
		p, o := s.players[a.ids], s.players[b.ids]
		if p != nil && o != nil && p != o && !slices.Contains(p.players, b.ids) {
			p.players, o.players = append(p.players, b.ids), append(o.players, a.ids)
		}
		return
	}
	if a.ids != (mcdb.PlayerIDs{}) {
		a, b = b, a
	}
	t := s.chunks[a.at]
	if t == nil || a == b {
		return
	}
	if b.ids != (mcdb.PlayerIDs{}) {
		if p := s.players[b.ids]; p != nil && !slices.Contains(p.chunks, a.at) {
			p.chunks, t.players = append(p.chunks, a.at), append(t.players, b.ids)
		}
		return
	}
	if o := s.chunks[b.at]; o != nil && !slices.Contains(t.chunks, b.at) {
		t.chunks, o.chunks = append(t.chunks, b.at), append(o.chunks, a.at)
	}
}

// abandon ends a passage that arrives nowhere: what it left waits for it no more.
func (s *PlayerSaves) abandon(p *passage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.saved == 1 {
		if w := s.waitsOf(p.at); w != nil {
			*w = slices.DeleteFunc(*w, func(o *passage) bool { return o == p })
			s.retryLater()
		}
	}
	// A side saved from now on waits for nothing.
	p.saved = 2
}

// waiting reports whether one of the passages keeps what it left from being stored. mu must be held.
func (s *PlayerSaves) waiting(passages []*passage) bool {
	return slices.ContainsFunc(passages, func(p *passage) bool { return !s.closing || time.Since(p.began) < passageOver })
}

// stopWaiting has what waits for a passage that began long ago stored without it: the server stops.
func (s *PlayerSaves) stopWaiting() {
	s.mu.Lock()
	s.closing = true
	s.mu.Unlock()
}

// replace puts a newer save in the place of t's.
func (t *tiedChunk) replace(sv *chunkSave) {
	if sv.seq > t.save.seq {
		takeBlockEntities(&sv.col, &t.save.col)
		sv.whole = sv.whole || t.save.whole
		t.save = sv
	}
}

// join adds a chunk's own save to the group its chunk is tied to, and reports false if it is
// tied to none.
func (s *PlayerSaves) join(sv *chunkSave) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.chunks[sv.at()]
	if t == nil {
		return false
	}
	t.replace(sv)
	return true
}

// tied reports whether the chunk is tied to a player.
func (s *PlayerSaves) tied(at tiedPos) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chunks[at] != nil
}

// saveGroup is what is stored together: every chunk and player tied to one another, directly or
// through others, as they were when it was put together.
type saveGroup struct {
	saves   []*chunkSave
	players []mcdb.LinkedPlayer
	// versions are the players' (keptPlayer.version).
	versions []uint64
	// waits is set while one of them has passages of which only one side is saved, or the store gets nothing (Pause).
	waits bool
}

// group collects n and what is tied to it. mu must be held.
func (s *PlayerSaves) group(n tiedNode) saveGroup {
	g := saveGroup{waits: s.paused.Load()}
	nodes, met := []tiedNode{n}, map[tiedNode]struct{}{n: {}}
	add := func(n tiedNode) {
		if _, had := met[n]; !had {
			met[n] = struct{}{}
			nodes = append(nodes, n)
		}
	}
	for i := 0; i < len(nodes); i++ {
		var chunks []tiedPos
		var players []mcdb.PlayerIDs
		var waits []*passage
		if n := nodes[i]; n.ids != (mcdb.PlayerIDs{}) {
			p := s.players[n.ids]
			if p == nil {
				continue
			}
			g.players, g.versions = append(g.players, p.LinkedPlayer), append(g.versions, p.version)
			chunks, players, waits = p.chunks, p.players, p.waits
		} else {
			t := s.chunks[n.at]
			if t == nil {
				continue
			}
			g.saves = append(g.saves, t.save)
			chunks, players, waits = t.chunks, t.players, t.waits
		}
		g.waits = g.waits || s.waiting(waits)
		for _, at := range chunks {
			add(tiedNode{at: at})
		}
		for _, ids := range players {
			add(tiedNode{ids: ids})
		}
	}
	return g
}

// storeTied stores the chunk or player n with everything tied to it, and notes on every chunk of it
// whether the store took it. Nil when nothing waits there, errSaveWaits when it may not be stored yet. Runs: anywhere but a region's tick.
func (s *PlayerSaves) storeTied(n tiedNode) error {
	s.commitMu.Lock()
	defer s.commitMu.Unlock()
	return s.storeGroup(n)
}

// storeGroup is storeTied for who holds commitMu.
func (s *PlayerSaves) storeGroup(n tiedNode) error {
	s.mu.Lock()
	g, closed := s.group(n), s.closed
	s.mu.Unlock()
	switch {
	case len(g.saves)+len(g.players) == 0:
		return nil
	case closed:
		return errSavesClosed
	case g.waits:
		for _, sv := range g.saves {
			sv.c.noteHeld(sv)
		}
		return errSaveWaits
	}
	start := time.Now()
	for _, sv := range g.saves {
		// A save of the chunk from before it was tied may still be on its way, or it loads from sv.
		sv.c.order.mu.Lock()
		sv.finish()
	}
	s.beginCommit(g.saves)
	err := s.commit(g)
	s.endCommit()
	// Each waits as long before the next save as if all of it were its own: it is saved with the others.
	cost := int64(time.Since(start))
	for _, sv := range g.saves {
		sv.c.saveCost.Store(cost)
		sv.c.noteStored(sv, err)
		sv.c.order.mu.Unlock()
	}
	if err != nil {
		s.mu.Lock()
		s.retryLater()
		s.mu.Unlock()
		return err
	}
	for _, ids := range s.untie(g) {
		s.storeKept(ids)
	}
	for _, sv := range g.saves {
		sv.c.d.forgetStored(sv)
	}
	return nil
}

// newChunk is a chunk a worker looks up in the store, and if it is not there makes and stores.
// Only that worker loads the chunk or stores it alone, but with what it is tied to it is stored by
// whichever worker comes first: a chunk that was made meanwhile must not go over that.
type newChunk struct {
	at tiedPos
	// mu is held while the made chunk is stored.
	mu sync.Mutex
	// known is set once the store was, or is being, given the chunk by someone else.
	known bool
}

// beginNew notes that the chunk at at is about to be looked up, and made if there is none. The
// caller ends it with endNew.
func (s *PlayerSaves) beginNew(at tiedPos) *newChunk {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := &newChunk{at: at, known: slices.ContainsFunc(s.committing, func(sv *chunkSave) bool { return sv.at() == at })}
	s.news[n] = struct{}{}
	return n
}

// endNew ends beginNew.
func (s *PlayerSaves) endNew(n *newChunk) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.news, n)
}

// store runs store unless the chunk is known by now, and reports whether it did.
func (n *newChunk) store(store func() error) (stored bool, err error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.known {
		return false, nil
	}
	return true, store()
}

// beginCommit notes that the store is about to be given saves: a chunk of theirs that is being
// made is not stored any more, or is by the time this returns. commitMu must be held.
func (s *PlayerSaves) beginCommit(saves []*chunkSave) {
	s.mu.Lock()
	s.committing = saves
	var made []*newChunk
	for n := range s.news {
		if slices.ContainsFunc(saves, func(sv *chunkSave) bool { return sv.at() == n.at }) {
			made = append(made, n)
		}
	}
	s.mu.Unlock()
	for _, n := range made {
		n.mu.Lock()
		n.known = true
		n.mu.Unlock()
	}
}

// endCommit ends beginCommit.
func (s *PlayerSaves) endCommit() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.committing = nil
}

// commit gives g to the store: in one commit if it can, else the chunks first, then the
// players. commitMu must be held.
func (s *PlayerSaves) commit(g saveGroup) error {
	var store any = s.store
	if len(g.saves) > 0 {
		store = g.saves[0].c.d.conf.Store
	}
	one := !slices.ContainsFunc(g.saves, func(sv *chunkSave) bool { return !sameStore(sv.c.d.conf.Store, store) })
	if ls, ok := store.(mcdb.LinkedStore); ok && one && (len(g.players) == 0 || sameStore(s.store, store)) {
		cols := make([]mcdb.LinkedColumn, len(g.saves))
		for i, sv := range g.saves {
			cols[i] = mcdb.LinkedColumn{Pos: sv.c.pos, Dim: sv.c.d.conf.Dim, Column: &sv.col}
		}
		return ls.StoreLinked(cols, g.players)
	}
	for _, sv := range g.saves {
		if err := sv.c.d.conf.Store.StoreColumn(sv.c.pos, sv.c.d.conf.Dim, &sv.col); err != nil {
			return err
		}
	}
	if s.store == nil {
		return nil
	}
	for _, p := range g.players {
		if err := s.store.StorePlayer(p.IDs, p.Data); err != nil {
			return err
		}
	}
	return nil
}

// sameStore reports whether a and b are one store.
func sameStore(a, b any) bool {
	return a != nil && b != nil && reflect.TypeOf(a).Comparable() && reflect.TypeOf(b).Comparable() && a == b
}

// untie drops what g stored, but not what was saved again meanwhile: that stays tied and is
// stored by its own save. It returns the players with newer data that no chunk's save takes along.
func (s *PlayerSaves) untie(g saveGroup) (left []mcdb.PlayerIDs) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sv := range g.saves {
		at := sv.at()
		t := s.chunks[at]
		if t.save != sv {
			continue
		}
		delete(s.chunks, at)
		for _, ids := range t.players {
			p := s.players[ids]
			p.chunks = slices.DeleteFunc(p.chunks, func(o tiedPos) bool { return o == at })
		}
		for _, other := range t.chunks {
			if o := s.chunks[other]; o != nil {
				o.chunks = slices.DeleteFunc(o.chunks, func(o tiedPos) bool { return o == at })
			}
		}
	}
	for i, pl := range g.players {
		ids := lastingIDs(pl.IDs)
		p := s.players[ids]
		switch {
		case p.version == g.versions[i]:
			for _, at := range p.chunks {
				t := s.chunks[at]
				t.players = slices.DeleteFunc(t.players, func(o mcdb.PlayerIDs) bool { return o == ids })
			}
			for _, other := range p.players {
				o := s.players[other]
				o.players = slices.DeleteFunc(o.players, func(o mcdb.PlayerIDs) bool { return o == ids })
			}
			delete(s.players, ids)
		case len(p.chunks) == 0:
			left = append(left, ids)
		}
	}
	return left
}

// storeKept stores the kept data of a player tied to no chunk, with the players it is tied to. commitMu must be held.
func (s *PlayerSaves) storeKept(ids mcdb.PlayerIDs) {
	for {
		s.mu.Lock()
		p := s.players[ids]
		if p == nil || len(p.chunks) > 0 || s.waiting(p.waits) || s.closed || s.paused.Load() {
			s.mu.Unlock()
			return
		}
		pl, version, tied := p.LinkedPlayer, p.version, len(p.players) > 0
		s.mu.Unlock()
		if tied {
			_ = s.storeGroup(tiedNode{ids: ids}) // tried again later
			return
		}
		err := s.store.StorePlayer(pl.IDs, pl.Data)
		s.mu.Lock()
		switch {
		case err != nil:
			s.retryLater()
			s.mu.Unlock()
			return
		case p.version == version:
			// Tied meanwhile, it would have a new version.
			delete(s.players, ids)
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
	}
}

// retryLater has everything kept tried again after a while. mu must be held.
func (s *PlayerSaves) retryLater() {
	if s.retries || s.closed || s.paused.Load() {
		return
	}
	s.retries, s.retryWait = true, unsavedRetry
	time.AfterFunc(s.retryWait, s.retry)
}

// retry tries everything kept again, and comes back while something is left.
func (s *PlayerSaves) retry() {
	s.storeAll()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.paused.Load() || len(s.players) == 0 && len(s.chunks) == 0 {
		s.retries = false
		return
	}
	s.retryWait = min(2*s.retryWait, maxUnsavedRetry)
	time.AfterFunc(s.retryWait, s.retry)
}

// storeAll tries to store everything kept but what waits for a passage, and returns how many players
// and chunks the store refused.
func (s *PlayerSaves) storeAll() (players, chunks int) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0, 0
	}
	places, ids := slices.Collect(maps.Keys(s.chunks)), slices.Collect(maps.Keys(s.players))
	s.mu.Unlock()
	for _, at := range places {
		if err := s.storeTied(tiedNode{at: at}); err != nil && !errors.Is(err, errSaveWaits) {
			chunks++ // noted on the chunk too
		}
	}
	for _, id := range ids {
		s.commitMu.Lock()
		s.storeKept(id)
		s.commitMu.Unlock()
		s.mu.Lock()
		if p := s.players[id]; p != nil && (chunks > 0 || len(p.chunks) == 0) && !s.group(tiedNode{ids: id}).waits {
			players++
		}
		s.mu.Unlock()
	}
	return players, chunks
}

// Flush gives the store everything kept, and returns an error if it did not take all of it.
// It does not flush the store. What is still on its way to another chunk is left for later. Runs:
// anywhere but a region's tick.
func (s *PlayerSaves) Flush() error {
	if players, chunks := s.storeAll(); players+chunks > 0 {
		return fmt.Errorf("world: %d players and %d chunks tied to players could not be saved", players, chunks)
	}
	return nil
}

// Close stores what is left, trying again a few times when the store refuses. Close it after
// the dimensions and before the store, which it leaves open.
func (s *PlayerSaves) Close() error {
	s.stopWaiting()
	for try := 0; ; try++ {
		err := s.Flush()
		if err == nil || try == closeRetries {
			s.mu.Lock()
			s.closed = true
			players, chunks := len(s.players), len(s.chunks)
			s.mu.Unlock()
			if err == nil && players+chunks > 0 {
				err = fmt.Errorf("world: %d players and %d chunks stay as they were saved before: something that left them did not arrive", players, chunks)
			}
			// A retry under way must not use the store once it is closed.
			s.commitMu.Lock()
			defer s.commitMu.Unlock()
			return err
		}
		time.Sleep(closeRetryWait)
	}
}
