package world

import (
	"errors"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix/internal/testwait"
)

// passWorld is a world with a dropped item of passGems diamonds stored in the chunk near, and a
// second region far away.
type passWorld struct {
	*tieWorld
	// db is the store under the dimension.
	db *mcdb.DB
	// near is the item's chunk, box a place for a box in it, and far the other region's chunk.
	near, far mcdb.ChunkPos
	box       cube.Pos
	// holdFar keeps far loaded.
	holdFar *Ticket
}

// passGems is how many diamonds the item holds.
const passGems = 5

func newPassWorld(t *testing.T) *passWorld {
	t.Helper()
	d, db := openDim(t, vanillaRegistry(t), t.TempDir())
	t.Cleanup(func() { _ = db.Close() })
	t.Cleanup(func() { _ = d.Close() })
	w := &passWorld{tieWorld: &tieWorld{t: t, d: d}, db: db, far: mcdb.ChunkPos{tieFar / 16, 0}, box: cube.Pos{3, 64, 3}}
	w.runtime.Store(1)
	d.SetBlockEntities(tieMaker{w.tieWorld})
	d.SetEntityLoader(w.load)
	d.KeepLoaded(Radius(8, 1, 8), true)
	w.holdFar = d.KeepLoaded(Radius(tieFar+8, 1, 8), true)
	runAt(t, d, w.far, func(*Region) {})
	runAt(t, d, w.near, func(r *Region) {
		r.SetBlockEntity(w.box, &tieBox{w: w.tieWorld})
		w.drop(r, passGems, mgl32.Vec3{8, 64, 8})
	})
	runAt(t, d, w.near, func(r *Region) {
		w.item(r)
		r.save(r.chunks[w.near], true, true)
	})
	w.wantStored(0, passGems, 0)
	return w
}

// item returns the item, which must be in r.
func (w *passWorld) item(r *Region) *Entity {
	for _, e := range r.entities {
		if _, ok := e.Owner().(*tieDrop); ok {
			return e
		}
	}
	w.t.Error("the item is not in the region")
	return nil
}

// stored counts the diamonds a crash now would leave: in the box, and dropped in near and in far.
func (w *passWorld) stored() (n [3]int) {
	for i, pos := range []mcdb.ChunkPos{w.near, w.far} {
		col, err := w.db.LoadColumn(pos, mcdb.Overworld)
		if errors.Is(err, mcdb.ErrNotFound) {
			continue
		}
		if err != nil {
			w.t.Error(err)
			continue
		}
		for _, be := range col.BlockEntities {
			n[0] += gemsIn(be.Data)
		}
		for _, e := range col.Entities {
			g, _ := e.Data["n"].(int32)
			n[1+i] += int(g)
		}
	}
	return n
}

// wantStored waits until the store has box diamonds in the box and near and far dropped ones.
func (w *passWorld) wantStored(box, near, far int) {
	w.t.Helper()
	want, end := [3]int{box, near, far}, time.Now().Add(testwait.Limit)
	for {
		got := w.stored()
		if got == want {
			return
		}
		if time.Now().After(end) {
			w.t.Fatalf("stored in the box, dropped near and dropped far: %v, want %v", got, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// send moves the item to far, as a command does.
func (w *passWorld) send(r *Region, e *Entity) {
	if r.owns(w.far) {
		w.t.Error("the two chunks are in one region")
	}
	if !e.Apply(Movement{Pos: mgl32.Vec3{tieFar + 8, 64, 8}, Teleport: true}) {
		w.t.Error("the item did not move")
	}
}

// TestEntityBackTheSameTick moves an item to another region's chunk and back in one tick, puts its
// diamonds in a box later, and checks that the chunk is still stored.
func TestEntityBackTheSameTick(t *testing.T) {
	w := newPassWorld(t)
	runAt(t, w.d, w.near, func(r *Region) {
		e := w.item(r)
		w.send(r, e)
		if !e.Apply(Movement{Pos: mgl32.Vec3{9, 64, 8}, Teleport: true}) {
			t.Error("the item did not move back")
		}
	})
	w.intoBox()
	w.wantStored(passGems, 0, 0)
}

// intoBox puts the item's diamonds in the box and saves its chunk.
func (w *passWorld) intoBox() {
	runAt(w.t, w.d, w.near, func(r *Region) {
		w.take(r, w.item(r))
		r.save(r.chunks[w.near], true, true)
	})
}

// take puts what e holds in the box, as a hopper.
func (w *passWorld) take(r *Region, e *Entity) {
	r.source = tieSource{c: r.chunks[w.near]}
	defer func() { r.source = tieSource{} }()
	be, _ := r.BlockEntity(w.box)
	it := e.Owner().(*tieDrop)
	be.(*tieBox).n, it.n = it.n, 0
	r.SaveBlockEntity(w.box)
	e.ItemsMoved()
	e.Remove()
}

// TestEntityTakenAsItSetsOff has an item set off to another region's chunk and be taken up in the
// same tick: the chunk it left is still stored.
func TestEntityTakenAsItSetsOff(t *testing.T) {
	w := newPassWorld(t)
	runAt(t, w.d, w.near, func(r *Region) {
		e := w.item(r)
		w.send(r, e)
		w.take(r, e)
	})
	runAt(t, w.d, w.near, func(r *Region) { r.save(r.chunks[w.near], true, true) })
	w.wantStored(passGems, 0, 0)
}

// TestEntityLeavesForClaimedSection has the region of an item take over the section the item is
// moving to in the same tick: the item waits for its chunk, and both chunks are stored.
func TestEntityLeavesForClaimedSection(t *testing.T) {
	w := newPassWorld(t)
	var hold *Ticket
	runAt(t, w.d, w.near, func(r *Region) {
		w.send(r, w.item(r))
		w.holdFar.Release()
		s := w.d.sectionOf(w.far)
		for end := time.Now().Add(testwait.Limit); ; time.Sleep(time.Millisecond) {
			w.d.mu.Lock()
			_, owned := w.d.sections[s]
			if !owned {
				w.d.claim(r, s)
			}
			w.d.mu.Unlock()
			if !owned {
				break
			}
			if time.Now().After(end) {
				t.Error("the far region did not end")
				return
			}
		}
		r.hold(w.far)
	})
	hold = w.d.KeepLoaded(Radius(tieFar+8, 1, 8), true)
	defer hold.Release()
	for here, end := false, time.Now().Add(testwait.Limit); !here; {
		runAt(t, w.d, w.far, func(r *Region) {
			if here = len(r.byChunk[w.far]) > 0; here {
				r.save(r.chunks[w.far], true, true)
			}
		})
		if time.Now().After(end) {
			t.Fatal("the item did not arrive")
		}
	}
	w.wantStored(0, 0, passGems)
}
