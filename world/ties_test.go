package world

import (
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/hxdb"
	"github.com/helix-bedrock/world/mcdb"
)

const (
	tiePlayers = 3
	// tieFar is where players go when they go far, in blocks.
	tieFar = 4000
	// tieBoxes is how many boxes stand in a row, tieGap blocks apart.
	tieBoxes = 8
	tieGap   = 8
)

// tieWorld is a world where diamonds go round between players, boxes, and dropped items, each by
// its own tick, with nothing in the test saying what belongs together.
type tieWorld struct {
	t       *testing.T
	d       *Dimension
	store   *gatedStore
	saves   *PlayerSaves
	runtime atomic.Uint64
	running atomic.Bool
	// leaving has every dropped item set off to a far chunk.
	leaving atomic.Bool
	players [tiePlayers]*tiePlayer
	// found is where count last found diamonds, for a failure to show.
	found []string
	// ledger checks each store on its own and keeps the last moves; nil for none.
	ledger *tieLedger
}

// note keeps a line about a move in r for a failure to show.
func (w *tieWorld) note(r *Region, format string, args ...any) {
	if w.ledger != nil {
		w.ledger.note("region %d tick %d: "+format, append([]any{r.id, r.ticks}, args...)...)
	}
}

// tiePlayer is a player with n diamonds. Its fields belong to its region.
type tiePlayer struct {
	w       *tieWorld
	i, n    int
	e       *Entity
	v       *Viewer
	removed chan struct{}
}

// tieDrop is a dropped item of n diamonds.
type tieDrop struct {
	w *tieWorld
	n int
}

// tieBox is a box that passes diamonds on to the next in the row, as a hopper.
type tieBox struct {
	gemBox
	w *tieWorld
}

// TickBlockEntity moves a diamond now and then.
func (b *tieBox) TickBlockEntity(r *Region, pos cube.Pos) {
	if b.n == 0 || !b.w.running.Load() || rand.IntN(8) > 0 { //nolint:gosec // a test
		return
	}
	switch to := (cube.Pos{(pos[0] + tieGap) % (tieBoxes * tieGap), pos[1], pos[2]}); rand.IntN(12) { //nolint:gosec // a test
	case 0:
		// As a dropper, into the next chunk.
		b.n--
		r.SaveBlockEntity(pos)
		b.w.drop(r, 1, mgl32.Vec3{float32(pos[0] + tieGap), 64, 5})
	case 1:
		// As a piston, which carries a box away.
		if o, ok := r.BlockEntity(to); ok {
			r.TakeBlockEntity(pos)
			r.SetBlockEntity(to, b)
			r.SetBlockEntity(pos, o)
		}
	default:
		if o, ok := r.BlockEntity(to); ok {
			b.n--
			o.(*tieBox).n++
			r.SaveBlockEntity(pos)
			r.SaveBlockEntity(to)
		}
	}
}

// tieMaker loads the boxes.
type tieMaker struct{ w *tieWorld }

// Load returns the saved box.
func (m tieMaker) Load(_ cube.Pos, saved map[string]any) (BlockEntity, bool) {
	return &tieBox{gemBox: gemBox{n: gemsIn(saved)}, w: m.w}, true
}

// New makes none.
func (tieMaker) New(uint32) BlockEntity { return nil }

func (o *tieDrop) config(id int64, pos mgl32.Vec3) EntityConfig {
	return EntityConfig{
		UniqueID: id, RuntimeID: o.w.runtime.Add(1), Pos: pos, Owner: o,
		Spawn: func(*Entity) []packet.Packet { return nil },
		Input: func(e *Entity) {
			switch {
			case !o.w.running.Load() || o.n == 0:
			case o.w.leaving.Load() && e.Position()[0] < tieFar/2 || rand.IntN(400) == 0: //nolint:gosec // a test
				// As through a portal, to a chunk nobody has loaded.
				to, n := e.Position(), o.n
				to[0] = tieFar + rand.Float32()*60 //nolint:gosec // a test
				o.w.note(e.Region(), "item %d of %d in %v travels to %v", id, n, e.chunk, chunkOf(to))
				o.n = 0
				e.Remove()
				e.TravelTo(o.w.d, chunkOf(to), func(r *Region) { o.w.drop(r, n, to) })
			default:
				e.Apply(Movement{Pos: e.Position().Add(mgl32.Vec3{rand.Float32()*2 - 1, 0, 0})}) //nolint:gosec // a test
			}
		},
		Save: func(e *Entity) (chunk.Entity, bool) {
			p := e.Position()
			return chunk.Entity{ID: id, Data: map[string]any{"identifier": "gem", "n": int32(o.n), "Pos": []float32{p[0], p[1], p[2]}}}, o.n > 0 //nolint:gosec // small
		},
	}
}

func (w *tieWorld) drop(r *Region, n int, pos mgl32.Vec3) {
	id := rand.Int64() //nolint:gosec // a test
	w.note(r, "item %d of %d dropped in %v, loaded %v", id, n, chunkOf(pos), r.chunks[chunkOf(pos)] != nil)
	r.Add(w.d.NewEntity((&tieDrop{w: w, n: n}).config(id, pos)))
}

func (w *tieWorld) load(r *Region, at mcdb.ChunkPos, saved chunk.Entity) bool {
	n, _ := saved.Data["n"].(int32)
	r.AddLoadedEntity(at, (&tieDrop{w: w, n: int(n)}).config(saved.ID, tiePos(saved.Data)))
	return true
}

func tiePos(data map[string]any) (pos mgl32.Vec3) {
	switch l := data["Pos"].(type) {
	case []float32:
		copy(pos[:], l)
	case []any:
		for i := range pos {
			pos[i], _ = l[i].(float32)
		}
	}
	return pos
}

func (p *tiePlayer) data() map[string]any { return map[string]any{"diamonds": int32(p.n)} } //nolint:gosec // small

// join puts the player in the world with what it was saved with.
func (p *tiePlayer) join(at mgl32.Vec3) {
	data, ok, err := p.w.saves.LoadPlayer(gemPlayer(p.i))
	if err != nil || !ok {
		p.w.t.Errorf("player %d does not load: %v, %v", p.i, ok, err)
	}
	n, _ := data["diamonds"].(int32)
	p.n, p.removed = int(n), make(chan struct{})
	p.v = p.w.d.AddViewer(func(packet.Packet) {}, func() {})
	p.v.Move(chunkOf(at), 3)
	p.e = p.w.d.NewEntity(EntityConfig{
		UniqueID: int64(1000 + p.i), RuntimeID: p.w.runtime.Add(1), Pos: at, Viewer: p.v, Owner: p,
		Spawn: func(*Entity) []packet.Packet { return nil }, Input: p.act,
		SavePlayer: func(*Entity) (mcdb.LinkedPlayer, bool) {
			return mcdb.LinkedPlayer{IDs: gemPlayer(p.i), Data: p.data()}, true
		},
		Removed: func(e *Entity) {
			p.w.note(e.Region(), "player %d leaves with %d", p.i, p.n)
			e.Region().SaveTied(e)
			close(p.removed)
		},
	})
	p.w.d.Add(p.e)
}

// leave takes the player out of the world and saves it.
func (p *tiePlayer) leave() {
	p.e.Remove()
	<-p.removed
	if err := p.w.saves.StorePlayer(gemPlayer(p.i), p.data()); err != nil {
		p.w.t.Error(err)
	}
	p.v.Close()
}

// act does one of the things a player does with items.
func (p *tiePlayer) act(e *Entity) {
	r := e.Region()
	if !p.w.running.Load() {
		return
	}
	pos := e.Position()
	switch rand.IntN(24) { //nolint:gosec // a test
	case 0, 1, 2: // clicks a box, any that is loaded
		at := cube.Pos{rand.IntN(tieBoxes) * tieGap, 64, 5} //nolint:gosec // a test
		if be, ok := r.BlockEntity(at); ok {
			b := be.(*tieBox)
			n := min(rand.IntN(11)-5, p.n) //nolint:gosec // a test
			n = max(n, -b.n)
			p.n, b.n = p.n-n, b.n+n
			r.SaveBlockEntity(at)
			p.w.note(r, "player %d puts %d in the box at %v", p.i, n, at)
		}
	case 3, 4: // throws some away
		if p.n > 0 {
			p.n--
			p.w.note(r, "player %d throws 1", p.i)
			p.w.drop(r, 1, pos.Add(mgl32.Vec3{rand.Float32()*32 - 16, 0, 0})) //nolint:gosec // a test
		}
	case 5, 6, 7: // picks one up
		for _, o := range r.AppendEntitiesIn(nil, pos[0]-24, pos[2]-24, pos[0]+24, pos[2]+24) {
			if it, ok := o.Owner().(*tieDrop); ok && it.n > 0 && !o.Removed() {
				p.n += it.n
				p.w.note(r, "player %d picks %d of %d up in %v, stands in %v", p.i, o.conf.UniqueID, it.n, o.chunk, e.chunk)
				it.n = 0
				o.ItemsMoved()
				o.Remove()
				break
			}
		}
	case 8: // makes another drop everything
		for _, o := range r.AppendPlayers(nil) {
			if v := o.Owner().(*tiePlayer); v != p && v.n > 0 {
				p.w.note(r, "player %d has player %d in %v drop %d", p.i, v.i, o.chunk, v.n)
				p.w.drop(r, v.n, o.Position())
				v.n = 0
				o.ItemsMoved()
			}
		}
	case 9: // is saved
		if !r.SaveTied(e) {
			if err := p.w.saves.StorePlayer(gemPlayer(p.i), p.data()); err != nil {
				p.w.t.Error(err)
			}
		}
	case 10: // goes elsewhere, now and then far away
		x := rand.Float32() * tieBoxes * tieGap //nolint:gosec // a test
		if rand.IntN(3) == 0 {                  //nolint:gosec // a test
			x += tieFar
		}
		pos[0] = x
		e.Apply(Movement{Pos: pos, Teleport: true})
		p.v.Move(chunkOf(pos), 3)
		p.w.note(r, "player %d goes to %v", p.i, chunkOf(pos))
	}
}

// count opens a copy of the files as they are now and returns the diamonds in boxes, in dropped
// items and on players.
func (w *tieWorld) count(dir string) (boxes, drops, players int) {
	w.t.Helper()
	db, err := hxdb.Config{Blocks: w.d.conf.Blocks, FlushInterval: -1}.Open(copyFiles(w.t, w.store, dir))
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	w.found = w.found[:0]
	for _, from := range []int32{0, tieFar / 16} {
		for x := from - 12; x < from+20; x++ {
			for z := range int32(3) {
				col, err := db.LoadColumn(mcdb.ChunkPos{x, z - 1}, mcdb.Overworld)
				if errors.Is(err, mcdb.ErrNotFound) {
					continue
				}
				if err != nil {
					w.t.Fatal(err)
				}
				for _, be := range col.BlockEntities {
					n := gemsIn(be.Data)
					boxes += n
					w.found = append(w.found, fmt.Sprintf("box at %v: %d", be.Pos, n))
				}
				for _, e := range col.Entities {
					n, _ := e.Data["n"].(int32)
					drops += int(n)
					w.found = append(w.found, fmt.Sprintf("item %d in chunk %v at %v: %d", e.ID, mcdb.ChunkPos{x, z - 1}, e.Data["Pos"], n))
				}
			}
		}
	}
	for i := range w.players {
		data, _, err := db.LoadPlayer(gemPlayer(i))
		if err != nil {
			w.t.Fatal(err)
		}
		n, _ := data["diamonds"].(int32)
		players += int(n)
		w.found = append(w.found, fmt.Sprintf("player %d: %d", i, n))
	}
	return boxes, drops, players
}

// TestItemsNeverSplit has players click boxes, throw, pick up, die, leave and travel, boxes pass
// items on over chunk borders and items drift there, while the disk refuses this and that. A crash at any
// moment, and the stop at the end, must leave every diamond exactly once.
func TestItemsNeverSplit(t *testing.T) {
	reg, dir := vanillaRegistry(t), t.TempDir()
	db, err := hxdb.Config{Blocks: reg.Blocks, FlushInterval: -1}.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	const want = tiePlayers * gemsEach
	w := &tieWorld{t: t, store: &gatedStore{DB: db}, ledger: newTieLedger(want)}
	w.store.stored = w.ledger.stored
	w.runtime.Store(1)
	w.saves = NewPlayerSaves(w.store, nil)
	conf := DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.PlayerSaves = w.store, reg.Blocks, reg.Biomes, w.saves
	conf.Log, conf.AutoSaveTicks, conf.SaveDelayTicks = slog.New(slog.DiscardHandler), 13, 4
	if w.d, err = New(conf); err != nil {
		t.Fatal(err)
	}
	w.d.SetBlockEntities(tieMaker{w})
	w.d.SetEntityLoader(w.load)
	w.d.Scheduler().SetTickLength(2 * time.Millisecond)
	for i := range w.players {
		w.players[i] = &tiePlayer{w: w, i: i, n: gemsEach}
		if err := w.saves.StorePlayer(gemPlayer(i), w.players[i].data()); err != nil {
			t.Fatal(err)
		}
	}
	for i := range tieBoxes {
		pos := cube.Pos{i * tieGap, 64, 5}
		runAt(t, w.d, mcdb.ChunkPos{int32(pos[0] >> 4), 0}, func(r *Region) { //nolint:gosec // small
			r.SetBlockEntity(pos, &tieBox{w: w})
		})
	}
	if err := w.store.Flush(); err != nil {
		t.Fatal(err)
	}
	for i, p := range w.players {
		p.join(mgl32.Vec3{float32(i * 20), 64, 5})
	}
	w.running.Store(true)
	moved := false
	for round := range 60 {
		switch rand.IntN(5) { //nolint:gosec // a test
		case 0:
			w.store.column.Store(rand.Int32N(gateModes)) //nolint:gosec // a test
			w.store.player.Store(rand.Int32N(gateModes)) //nolint:gosec // a test
			w.store.linked.Store(rand.Int32N(gateModes)) //nolint:gosec // a test
		case 1, 2:
			w.store.all(gateOpen)
		}
		time.Sleep(time.Duration(rand.IntN(60)) * time.Millisecond) //nolint:gosec // a test
		if rand.IntN(3) == 0 {                                      //nolint:gosec // a test
			_ = w.store.Flush() // the disk may refuse
		}
		if round%6 == 5 {
			p := w.players[rand.IntN(tiePlayers)] //nolint:gosec // a test
			p.leave()
			p.join(mgl32.Vec3{rand.Float32() * 60, 64, 5}) //nolint:gosec // a test
		}
		if lines := w.ledger.found(); lines != "" {
			t.Fatalf("round %d: a crash after the last store below would not leave %d diamonds:\n%s", round, want, lines)
		}
		before := slices.Clone(w.found)
		b, dr, p := w.count(dir)
		if b+dr+p != want {
			t.Fatalf("round %d: a crash leaves %d diamonds of %d: %d in boxes, %d dropped, %d on players\nnow  %q\nlast %q\n%s", round, b+dr+p, want, b, dr, p, w.found, before, w.ledger.recent())
		}
		moved = moved || b > 0 && dr > 0
	}
	if !moved {
		t.Error("nothing the players did reached the disk")
	}
	// The server stops in the middle of it all, with items on their way to chunks that a busy
	// machine takes long to load.
	w.store.all(gateOpen)
	w.store.slow.Store(int64(300 * time.Millisecond))
	w.leaving.Store(true)
	time.Sleep(50 * time.Millisecond)
	for _, p := range w.players {
		p.leave()
	}
	if err := errors.Join(w.d.Close(), w.saves.Close()); err != nil {
		t.Error(err)
	}
	w.running.Store(false)
	if b, dr, p := w.count(dir); b+dr+p != want {
		t.Errorf("closed: %d diamonds of %d: %d in boxes, %d dropped, %d on players\n%q", b+dr+p, want, b, dr, p, w.found)
	}
	if n := len(w.saves.players) + len(w.saves.chunks); n > 0 {
		t.Errorf("%d players and chunks are still kept", n)
	}
	if err := w.store.Close(); err != nil {
		t.Error(err)
	}
}

// TestThrownItemWaitsForItsSource has a box give its diamonds to an item in another region's
// loaded chunk, and that chunk saved after the item was sent there and before it joined. A crash
// then must find the diamonds once: the box, which waits for the item to arrive, still has them.
func TestThrownItemWaitsForItsSource(t *testing.T) {
	const gems = 5
	w := &tieWorld{t: t}
	w.runtime.Store(1)
	d, db := openDim(t, vanillaRegistry(t), t.TempDir())
	defer func() { _ = db.Close() }()
	w.d = d
	d.SetBlockEntities(tieMaker{w})
	d.SetEntityLoader(w.load)
	near, far, box := mcdb.ChunkPos{}, mcdb.ChunkPos{tieFar / 16, 0}, cube.Pos{3, 64, 3}
	defer d.KeepLoaded(Radius(8, 1, 8), true).Release()
	defer d.KeepLoaded(Radius(tieFar+8, 1, 8), true).Release()
	runAt(t, d, far, func(*Region) {})
	saved := func(pos mcdb.ChunkPos) (boxes, drops int) {
		col, err := db.LoadColumn(pos, mcdb.Overworld)
		if errors.Is(err, mcdb.ErrNotFound) {
			return 0, 0
		}
		if err != nil {
			t.Error(err)
			return 0, 0
		}
		for _, be := range col.BlockEntities {
			boxes += gemsIn(be.Data)
		}
		for _, e := range col.Entities {
			n, _ := e.Data["n"].(int32)
			drops += int(n)
		}
		return boxes, drops
	}
	settle := func(c *Chunk) {
		for c.saving.Load() > 0 {
			time.Sleep(time.Millisecond)
		}
	}
	runAt(t, d, near, func(r *Region) {
		r.SetBlockEntity(box, &tieBox{gemBox: gemBox{n: gems}, w: w})
		r.save(r.chunks[near], true, true)
		settle(r.chunks[near])
	})
	thrown, checked := make(chan struct{}), make(chan struct{})
	runAt(t, d, near, func(r *Region) {
		if r.owns(far) {
			t.Error("the two chunks are in one region")
		}
		// Queued before the item, so it runs while the item still waits to join.
		d.RunAt(far, func(o *Region) {
			defer close(checked)
			<-thrown
			c := o.chunks[far]
			c.dirty = true
			o.save(c, true, true)
			settle(c)
			inBox, _ := saved(near)
			if _, dropped := saved(far); inBox+dropped != gems {
				t.Errorf("a crash before the item joined leaves %d diamonds of %d: %d in the box, %d dropped", inBox+dropped, gems, inBox, dropped)
			}
		})
		be, _ := r.BlockEntity(box)
		be.(*tieBox).n = 0
		r.source = tieSource{c: r.chunks[near]}
		r.SaveBlockEntity(box)
		w.drop(r, gems, mgl32.Vec3{tieFar + 8, 64, 8})
		r.source = tieSource{}
		close(thrown)
	})
	<-checked
	if err := d.Close(); err != nil {
		t.Error(err)
	}
	inBox, _ := saved(near)
	if _, dropped := saved(far); inBox != 0 || dropped != gems {
		t.Errorf("closed: %d diamonds in the box and %d dropped, want 0 and %d", inBox, dropped, gems)
	}
}

// TestTiesEnd ties chunks and a player in one region and checks that one save takes all of them
// and ends it, and that nothing is tied by a tick in which nothing moved.
func TestTiesEnd(t *testing.T) {
	d, db := openDim(t, vanillaRegistry(t), t.TempDir())
	defer func() { _ = db.Close() }()
	defer func() { _ = d.Close() }()
	d.SetBlockEntities(gemBoxes{})
	defer d.KeepLoaded(Radius(24, 3, 16), true).Release()
	for x := range int32(3) {
		runAt(t, d, mcdb.ChunkPos{x, 0}, func(*Region) {})
	}
	runAt(t, d, mcdb.ChunkPos{}, func(r *Region) {
		at := []*Chunk{r.chunks[mcdb.ChunkPos{0, 0}], r.chunks[mcdb.ChunkPos{1, 0}], r.chunks[mcdb.ChunkPos{2, 0}]}
		for i, c := range at {
			if c.tied != nil {
				t.Errorf("chunk %d is tied before anything moved", i)
			}
		}
		r.source = tieSource{c: at[0]}
		r.SetBlockEntity(cube.Pos{3, 64, 3}, &gemBox{n: 1})
		if at[0].tied != nil {
			t.Error("a chunk is tied to itself")
		}
		r.SetBlockEntity(cube.Pos{19, 64, 3}, &gemBox{n: 1})
		r.source = tieSource{c: at[1]}
		r.SetBlockEntity(cube.Pos{35, 64, 3}, &gemBox{n: 1})
		r.source = tieSource{}
		if g := at[0].tied; g == nil || len(g.chunks) != 3 || slices.ContainsFunc(at, func(c *Chunk) bool { return c.tied != g }) {
			t.Fatalf("the three chunks are not one group: %+v", g)
		}
		r.save(at[2], false, true)
		for i, c := range at {
			if c.tied != nil || c.dirty {
				t.Errorf("chunk %d: tied %v, dirty %v after the save", i, c.tied != nil, c.dirty)
			}
		}
	})
}

// benchLine is a dimension with a hopper line of n chunks: a box in each, passing one item on.
func benchLine(b *testing.B, n int, save func(r *Region, at []*Chunk)) {
	reg := vanillaRegistry(b)
	db, err := hxdb.Config{Blocks: reg.Blocks}.Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	conf := DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.SaveDelayTicks, conf.AutoSaveTicks = db, reg.Blocks, reg.Biomes, 1<<20, -1
	d, err := New(conf)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	defer d.KeepLoaded(Radius(int32(n*8), 3, int32(n*8)), false).Release() //nolint:gosec // small
	for x := range int32(n) {                                              //nolint:gosec // small
		runAt(b, d, mcdb.ChunkPos{x, 0}, func(*Region) {})
	}
	runAt(b, d, mcdb.ChunkPos{}, func(r *Region) {
		at := make([]*Chunk, n)
		for i := range at {
			at[i] = r.chunks[mcdb.ChunkPos{int32(i), 0}] //nolint:gosec // small
			r.SetBlockEntity(cube.Pos{i*16 + 3, 64, 3}, &gemBox{n: 1})
		}
		b.ReportAllocs()
		for i := 0; b.Loop(); i++ {
			for x := range at {
				be, _ := r.BlockEntity(cube.Pos{x*16 + 3, 64, 3})
				be.(*gemBox).n = 1 + (i+x)%60
				r.source = tieSource{c: at[x]}
				r.SaveBlockEntity(cube.Pos{x*16 + 3, 64, 3})
				r.SaveBlockEntity(cube.Pos{(x+1)%n*16 + 3, 64, 3})
			}
			r.source = tieSource{}
			save(r, at)
			for _, c := range at {
				for c.saving.Load() > 0 {
					time.Sleep(50 * time.Microsecond)
				}
			}
		}
	})
}

// BenchmarkSaveLine saves a hopper line over chunk borders, as one and each chunk on its own,
// the worker's part and the disk with it.
func BenchmarkSaveLine(b *testing.B) {
	for _, n := range []int{1, 8, 64} {
		b.Run(fmt.Sprintf("together/%d", n), func(b *testing.B) {
			benchLine(b, n, func(r *Region, at []*Chunk) { r.save(at[0], true, true) })
		})
		b.Run(fmt.Sprintf("apart/%d", n), func(b *testing.B) {
			benchLine(b, n, func(r *Region, at []*Chunk) {
				for _, c := range at {
					c.tied, c.itemsMoved = nil, false
					r.save(c, true, true)
				}
			})
		})
	}
}
