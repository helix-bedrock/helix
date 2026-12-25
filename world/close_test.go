package world

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/hxdb"
	"github.com/helix-bedrock/world/mcdb"
)

// slowStore holds the loads of far chunks back until open is closed, and with refuse set then
// does not give them.
type slowStore struct {
	*hxdb.DB
	asked, open chan struct{}
	refuse      atomic.Bool
}

// closeFar is where the slow chunks begin.
const closeFar = 1000

func (s *slowStore) LoadColumn(pos mcdb.ChunkPos, dim mcdb.Dimension) (*chunk.Column, error) {
	if pos[0] >= closeFar {
		select {
		case s.asked <- struct{}{}:
		default:
		}
		<-s.open
		if s.refuse.Load() {
			return nil, mcdb.ErrUnsaved
		}
	}
	return s.DB.LoadColumn(pos, dim)
}

// closeWorld is an overworld and a Nether on one store and one PlayerSaves, with ten diamonds in
// a box at closeBox.
type closeWorld struct {
	store     *slowStore
	saves     *PlayerSaves
	sched     *Scheduler
	over, hot *Dimension
	w         *tieWorld
}

var closeBox = cube.Pos{3, 64, 3}

func newCloseWorld(t *testing.T) *closeWorld {
	t.Helper()
	reg := vanillaRegistry(t)
	db, err := hxdb.Config{Blocks: reg.Blocks, FlushInterval: -1}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &closeWorld{store: &slowStore{DB: db, asked: make(chan struct{}, 1), open: make(chan struct{})}, w: &tieWorld{}}
	c.w.runtime.Store(1)
	c.saves, c.sched = NewPlayerSaves(c.store, nil), NewScheduler(4)
	conf := DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.PlayerSaves, conf.Scheduler = c.store, reg.Blocks, reg.Biomes, c.saves, c.sched
	for _, at := range []struct {
		d   **Dimension
		dim mcdb.Dimension
	}{{&c.over, mcdb.Overworld}, {&c.hot, mcdb.Nether}} {
		conf.Dim = at.dim
		d, err := New(conf)
		if err != nil {
			t.Fatal(err)
		}
		d.SetBlockEntities(gemBoxes{})
		*at.d = d
	}
	c.over.KeepLoaded(Chunks(mcdb.ChunkPos{}), true)
	c.hot.KeepLoaded(Chunks(mcdb.ChunkPos{}), true)
	for _, d := range []*Dimension{c.over, c.hot} {
		runAt(t, d, mcdb.ChunkPos{}, func(r *Region) { r.SetBlockEntity(closeBox, &gemBox{n: 10}) })
		<-d.SaveAll()
	}
	return c
}

// send takes four diamonds out of the box of r and sends them to the chunk at pos of to.
func (c *closeWorld) send(r *Region, to *Dimension, pos mcdb.ChunkPos) {
	be, _ := r.BlockEntity(closeBox)
	be.(*gemBox).n -= 4
	r.SaveBlockEntity(closeBox)
	at := mgl32.Vec3{float32(pos[0])*16 + 8, 64, float32(pos[1])*16 + 8}
	drop := func(n int) *Entity {
		return to.NewEntity((&tieDrop{w: c.w, n: n}).config(int64(c.w.runtime.Add(1)), at))
	} //nolint:gosec // small
	gone := r.Dimension().NewEntity((&tieDrop{w: c.w, n: 4}).config(int64(c.w.runtime.Add(1)), mgl32.Vec3{8, 64, 8})) //nolint:gosec // small
	e, ok := r.AddEntityNow(gone.conf)
	if !ok {
		return
	}
	e.Remove()
	e.TravelTo(to, pos, func(r *Region) { r.d.Add(drop(4)) })
}

// close closes both dimensions, as a server does.
func (c *closeWorld) close() error { return errors.Join(CloseAll(c.over, c.hot), c.saves.Close()) }

// check ends the test: the want diamonds are in the store, once each.
func (c *closeWorld) check(t *testing.T, err error, want int) {
	t.Helper()
	if err != nil {
		t.Error("close:", err)
	}
	c.sched.Close()
	boxes, drops := 0, 0
	for _, dim := range []mcdb.Dimension{mcdb.Overworld, mcdb.Nether} {
		for _, pos := range []mcdb.ChunkPos{{}, {closeFar, 0}, {closeFar + 9, 0}} {
			col, err := c.store.DB.LoadColumn(pos, dim)
			if err != nil {
				continue
			}
			for _, be := range col.BlockEntities {
				boxes += gemsIn(be.Data)
			}
			for _, e := range col.Entities {
				n, _ := e.Data["n"].(int32)
				drops += int(n)
			}
		}
	}
	if boxes+drops != want {
		t.Errorf("%d diamonds of %d in the store: %d in boxes, %d dropped", boxes+drops, want, boxes, drops)
	}
	if err := c.store.Close(); err != nil {
		t.Error(err)
	}
}

// TestCloseKeepsTravellers closes the world while an item is on its way to a chunk that is still
// loading, in its own dimension and in another.
func TestCloseKeepsTravellers(t *testing.T) {
	for _, name := range []string{"same dimension", "other dimension"} {
		t.Run(name, func(t *testing.T) {
			c := newCloseWorld(t)
			to := c.over
			if name == "other dimension" {
				to = c.hot
			}
			runAt(t, c.over, mcdb.ChunkPos{}, func(r *Region) { c.send(r, to, mcdb.ChunkPos{closeFar, 0}) })
			<-c.store.asked
			done := make(chan error)
			go func() { done <- c.close() }()
			for closing := false; !closing; {
				to.mu.Lock()
				closing = to.closing
				to.mu.Unlock()
			}
			close(c.store.open)
			c.check(t, <-done, 20)
		})
	}
}

// TestCloseKeepsLastTick closes the world while a tick runs that then sends items off: to another
// chunk, another dimension, and by adding an entity.
func TestCloseKeepsLastTick(t *testing.T) {
	for _, name := range []string{"same dimension", "other dimension", "from the last to close", "added"} {
		t.Run(name, func(t *testing.T) {
			c := newCloseWorld(t)
			close(c.store.open)
			from, to := c.over, c.over
			switch name {
			case "other dimension":
				to = c.hot
			case "from the last to close":
				from = c.hot
			}
			in, done := make(chan struct{}), make(chan error)
			from.RunAt(mcdb.ChunkPos{}, func(r *Region) {
				close(in)
				for closing := false; !closing; {
					from.mu.Lock()
					closing = from.closing
					from.mu.Unlock()
				}
				if name == "added" {
					be, _ := r.BlockEntity(closeBox)
					be.(*gemBox).n -= 4
					r.SaveBlockEntity(closeBox)
					r.Add(from.NewEntity((&tieDrop{w: c.w, n: 4}).config(99, mgl32.Vec3{8, 64, 8})))
					return
				}
				c.send(r, to, mcdb.ChunkPos{closeFar, 0})
			})
			<-in
			go func() { done <- c.close() }()
			c.check(t, <-done, 20)
		})
	}
}

// TestCloseWithoutArrival closes the world while the store refuses the chunk an item is on its way
// to, again and again: the item is back where it was last saved.
func TestCloseWithoutArrival(t *testing.T) {
	c := newCloseWorld(t)
	defer func(was time.Duration) { closePatience = was }(closePatience)
	closePatience = 50 * time.Millisecond
	c.store.refuse.Store(true)
	runAt(t, c.over, mcdb.ChunkPos{}, func(r *Region) { c.send(r, c.hot, mcdb.ChunkPos{closeFar, 0}) })
	<-c.store.asked
	close(c.store.open)
	if err := c.close(); err == nil {
		t.Error("closing does not tell that something is not saved")
	}
	c.store.refuse.Store(false)
	c.check(t, nil, 20)
}

// TestCloseWaitsForSlowLoad closes the world while the chunk an item is on its way to takes longer
// to load than closing waits for one that nobody loads: the item arrives and is saved there, and
// what changed in the chunk it left is saved too.
func TestCloseWaitsForSlowLoad(t *testing.T) {
	c := newCloseWorld(t)
	defer func(was time.Duration) { closePatience = was }(closePatience)
	closePatience = 50 * time.Millisecond
	runAt(t, c.over, mcdb.ChunkPos{}, func(r *Region) {
		c.send(r, c.hot, mcdb.ChunkPos{closeFar, 0})
		be, _ := r.BlockEntity(closeBox)
		be.(*gemBox).n += 5
		r.SaveBlockEntity(closeBox)
	})
	<-c.store.asked
	time.AfterFunc(10*closePatience, func() { close(c.store.open) })
	c.check(t, c.close(), 25)
}

// TestHandOverWithoutOwner hands an item over to a chunk whose region is gone by the time the
// region it was sent to takes it: the chunk is loaded and has the item, which was in no list
// meanwhile.
func TestHandOverWithoutOwner(t *testing.T) {
	c := newCloseWorld(t)
	close(c.store.open)
	at := mgl32.Vec3{closeFar*16 + 8, 64, 8}
	e := c.over.NewEntity((&tieDrop{w: c.w, n: 4}).config(99, at))
	runAt(t, c.over, mcdb.ChunkPos{}, func(r *Region) { r.arriveEntity(e) })
	c.check(t, c.close(), 24)
}

// TestCloseKeepsLateWork closes the world while so many loaded chunks join a region that its last
// tick leaves some for the next, with an item thrown into one of them.
func TestCloseKeepsLateWork(t *testing.T) {
	c := newCloseWorld(t)
	close(c.store.open)
	held, ok := c.over.Hold()
	if !ok {
		t.Fatal("not held")
	}
	origin := mcdb.ChunkPos{}
	c.over.runAt(origin, entry{arrival: true, pos: origin, fn: func(*Region) { time.Sleep(2 * arriveBudget) }})
	c.over.runAt(origin, entry{arrival: true, pos: origin, fn: func(*Region) {}})
	c.over.runAt(origin, entry{fn: func(r *Region) {
		r.d.Add(r.d.NewEntity((&tieDrop{w: c.w, n: 4}).config(99, mgl32.Vec3{8, 64, 8})))
	}})
	done := make(chan error)
	go func() { done <- c.close() }()
	for closing := false; !closing; {
		c.over.mu.Lock()
		closing = c.over.closing
		c.over.mu.Unlock()
	}
	held.Release()
	c.check(t, <-done, 24)
}
