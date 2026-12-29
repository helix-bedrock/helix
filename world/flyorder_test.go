package world

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
)

// stepGenerator makes an empty chunk for each step it is given, and none without.
type stepGenerator struct {
	step, done chan struct{}
	mu         sync.Mutex
	made       map[mcdb.ChunkPos]int // how many were made up to each, itself too
}

// Generate waits for a step.
func (g *stepGenerator) Generate(pos mcdb.ChunkPos, _ *chunk.Chunk) error {
	<-g.step
	g.mu.Lock()
	g.made[pos] = len(g.made) + 1
	g.mu.Unlock()
	g.done <- struct{}{}
	return nil
}

// has reports whether the chunk at pos was made.
func (g *stepGenerator) has(pos mcdb.ChunkPos) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.made[pos] > 0
}

// until gives steps as long as chunks are asked for, until done.
func (g *stepGenerator) until(t *testing.T, what string, done func() bool) {
	t.Helper()
	waitFor(t, what, func() bool {
		for {
			select {
			case g.step <- struct{}{}:
				<-g.done
			case <-time.After(TickDuration):
				return done()
			}
		}
	})
}

// TestFlyerGetsChunksAhead has a player fly over new land faster than its chunks are made: of
// the 17 new ones each move brings into its view, 11 of them held, few are made before the next
// move. Those must be the ones where it is, not where it was when they were asked for. After the
// flight the whole view must be there. The flight waits for the chunks, not for a time, so a slow
// computer makes no difference.
func TestFlyerGetsChunksAhead(t *testing.T) {
	// most is how many chunks may be made after a move up to the one the player is in: one the
	// worker had taken on before the move, one whose turn it was as the oldest load, then that one.
	// When those two fall into the same move depends on the picks before, saves too.
	const radius, moves, most = 8, 60, 3
	for _, perMove := range []int{2, 7} {
		gen := &stepGenerator{step: make(chan struct{}), done: make(chan struct{}), made: map[mcdb.ChunkPos]int{}}
		d, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) { c.Generator, c.Workers = gen, 1 })
		if err := d.Scheduler().Sprint(MaxTickRun, nil); err != nil { // the moves need not wait for the clock
			t.Fatal(err)
		}
		var at mcdb.ChunkPos
		v := d.AddViewer(func(packet.Packet) {}, func() {})
		ask := func(fn func(r *Region) bool) bool {
			got := make(chan bool, 1)
			d.postViewer(v, func(r *Region) { got <- fn(r) })
			return <-got
		}
		whole := func() bool {
			return ask(func(r *Region) bool {
				return !slices.ContainsFunc(chunksInRadius(nil, at, radius), func(pos mcdb.ChunkPos) bool {
					sent, _, _ := r.ViewerChunkZone(v, pos)
					return !sent
				})
			})
		}
		v.Move(at, radius)
		gen.until(t, "the first view", whole)
		under := 0
		for range moves {
			at[1]++
			v.Move(at, radius)
			waitFor(t, "the move", func() bool { return ask(func(*Region) bool { return v.lastCentre == at }) })
			for made := 0; made < perMove || made < most && !gen.has(at); made++ {
				gen.step <- struct{}{}
				<-gen.done
			}
			if gen.has(at) {
				under++
			}
		}
		t.Logf("%d chunks a move: the one the player got to had been made in time %d of %d times", perMove, under, moves)
		if under < moves {
			t.Errorf("%d chunks a move: the one the player got to had been made in time only %d of %d times", perMove, under, moves)
		}
		gen.until(t, "the whole view after the flight", whole)
		v.Close()
		closed := make(chan error, 1)
		go func() { closed <- d.Close() }()
		gen.until(t, "the dimension to close", func() bool { return len(closed) > 0 })
		_ = db.Close()
	}
}

// TestZonesOfJoinersInTurn has players join far apart at once: the zones they wait for to be
// spawned must be made one after another, before the ring beside any of them, so that the first
// player does not wait for the last one's.
func TestZonesOfJoinersInTurn(t *testing.T) {
	const players, radius, apart = 4, 8, 100
	gen := &stepGenerator{step: make(chan struct{}), done: make(chan struct{}), made: map[mcdb.ChunkPos]int{}}
	d, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) { c.Generator, c.Workers = gen, 1 })
	defer func() { _ = db.Close() }()
	var views [players]*Viewer
	for i := range views {
		views[i] = d.AddViewer(func(packet.Packet) {}, func() {})
		views[i].Move(mcdb.ChunkPos{int32(i * apart), 0}, radius)
	}
	for _, v := range views {
		waitFor(t, "the zones to be asked for", func() bool {
			asked := make(chan bool, 1)
			d.postViewer(v, func(*Region) { asked <- v.lastRadius == radius })
			return <-asked
		})
	}
	gen.until(t, "the players to be spawned", func() bool {
		return !slices.ContainsFunc(views[:], func(v *Viewer) bool {
			select {
			case <-v.Ready():
				return false
			default:
				return true
			}
		})
	})
	for i, v := range views {
		zone := chunksSimulated(nil, mcdb.ChunkPos{int32(i * apart), 0}, d.conf.SimulationDistance)
		last := 0
		for _, pos := range zone {
			last = max(last, gen.made[pos])
		}
		t.Logf("player %d's zone was there after %d chunks", i, last)
		// Half a zone more for the oldest load, which is taken now and then (oldestEvery).
		if most := (i+1)*len(zone) + len(zone)/2; last > most {
			t.Errorf("player %d's zone was there after %d chunks, want at most %d", i, last, most)
		}
		v.Close()
	}
	closed := make(chan error, 1)
	go func() { closed <- d.Close() }()
	gen.until(t, "the dimension to close", func() bool { return len(closed) > 0 })
}

// TestZonesOfMovedInTurn has players who were let in long ago taken to far places at once: their
// zones must be made one after another too, not all by turns by how near each chunk is to its
// player, for which a generator would need the terrain of every place at the same time.
func TestZonesOfMovedInTurn(t *testing.T) {
	const players, radius, apart = 6, 8, 100
	gen := &stepGenerator{step: make(chan struct{}), done: make(chan struct{}), made: map[mcdb.ChunkPos]int{}}
	d, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) { c.Generator, c.Workers = gen, 1 })
	defer func() { _ = db.Close() }()
	var views [players]*Viewer
	still := func() bool { return d.pool.still() }
	for i := range views {
		views[i] = d.AddViewer(func(packet.Packet) {}, func() {})
		views[i].Move(mcdb.ChunkPos{}, radius)
	}
	gen.until(t, "the players to be spawned", func() bool {
		return still() && !slices.ContainsFunc(views[:], func(v *Viewer) bool {
			select {
			case <-v.Ready():
				return false
			default:
				return true
			}
		})
	})
	centre := func(i int) mcdb.ChunkPos { return mcdb.ChunkPos{int32((i + 1) * apart), 0} }
	for i, v := range views {
		v.Move(centre(i), radius)
	}
	for i, v := range views {
		waitFor(t, "the zones to be asked for", func() bool {
			asked := make(chan bool, 1)
			d.postViewer(v, func(*Region) { asked <- v.lastRadius == radius && v.lastCentre == centre(i) })
			return <-asked
		})
	}
	before := len(gen.made)
	gen.until(t, "the views to be made", still)
	// The turns are drawn as the regions tick, so the players come in any order.
	var last [players]int
	var zone int
	for i := range views {
		around := chunksSimulated(nil, centre(i), d.conf.SimulationDistance)
		zone = len(around)
		for _, pos := range around {
			last[i] = max(last[i], gen.made[pos]-before)
		}
	}
	slices.Sort(last[:])
	t.Logf("zones of %d chunks were there after %v chunks", zone, last)
	// With the ring beside each zone, some as large again, and the turns of the oldest load.
	for i, n := range last {
		if most := (i + 1) * 5 * zone / 2; n > most {
			t.Errorf("zone %d was there after %d chunks, want at most %d", i, n, most)
		}
	}
	for _, v := range views {
		v.Close()
	}
	closed := make(chan error, 1)
	go func() { closed <- d.Close() }()
	gen.until(t, "the dimension to close", func() bool { return len(closed) > 0 })
}

// TestStandingBesideFlyer has a player join while another flies, long since, faster than the chunks
// around it are made: the chunks the flyer left behind before they were made must not take the turns
// of the oldest load, which are all the standing player gets.
func TestStandingBesideFlyer(t *testing.T) {
	const radius, apart, moves, perMove = 8, 1000, 100, 2
	gen := &stepGenerator{step: make(chan struct{}), done: make(chan struct{}), made: map[mcdb.ChunkPos]int{}}
	d, db := openDimWith(t, vanillaRegistry(t), t.TempDir(), func(c *Config) { c.Generator, c.Workers = gen, 1 })
	defer func() { _ = db.Close() }()
	if err := d.Scheduler().Sprint(MaxTickRun, nil); err != nil { // the moves need not wait for the clock
		t.Fatal(err)
	}
	join := func(at mcdb.ChunkPos) *Viewer {
		v := d.AddViewer(func(packet.Packet) {}, func() {})
		v.Move(at, radius)
		// No chunk more than that takes: the rest of the view is what the test is about.
		for {
			select {
			case <-v.Ready():
				return v
			case gen.step <- struct{}{}:
				<-gen.done
			}
		}
	}
	at, stand := mcdb.ChunkPos{}, mcdb.ChunkPos{apart, 0}
	flyer := join(at)
	fly := func() {
		for range moves {
			at[1]++
			flyer.Move(at, radius)
			waitFor(t, "the move", func() bool {
				got := make(chan bool, 1)
				d.postViewer(flyer, func(*Region) { got <- flyer.lastCentre == at })
				return <-got
			})
			for range perMove {
				gen.step <- struct{}{}
				<-gen.done
			}
		}
	}
	view := chunksInRadius(nil, stand, radius)
	made := func() (n int) {
		for _, pos := range view {
			if gen.has(pos) {
				n++
			}
		}
		return n
	}
	fly()
	standing := join(stand)
	before := made()
	fly()
	if before == len(view) {
		t.Fatal("the standing player had the whole view before the flight")
	}
	// Some of the oldest loads are the flyer's own.
	got, least := made()-before, moves*perMove/oldestEvery/2
	t.Logf("the standing player had %d of %d and got %d of the %d chunks made", before, len(view), got, moves*perMove)
	if got < least {
		t.Errorf("the standing player got %d of the %d chunks made, want at least %d", got, moves*perMove, least)
	}
	flyer.Close()
	standing.Close()
	closed := make(chan error, 1)
	go func() { closed <- d.Close() }()
	gen.until(t, "the dimension to close", func() bool { return len(closed) > 0 })
}

// TestPoolReorder checks that a load moves both ways among the others, while another job of its
// chunk and a load others wait for too are never put back.
func TestPoolReorder(t *testing.T) {
	p := newPool(1)
	hold, running := make(chan struct{}), make(chan struct{})
	p.do(mcdb.ChunkPos{9, 9}, prioNeeded, func() { close(running); <-hold })
	<-running
	var got []string
	add := func(x int32, name string, prio priority, load *chunkLoad) {
		p.queue(mcdb.ChunkPos{x, 0}, poolJob{fn: func() { got = append(got, name) }, prio: prio, load: load})
	}
	add(1, "behind", zonePriority(maxTurn, 1), &chunkLoad{})
	add(2, "ahead", zonePriority(maxTurn, 60), &chunkLoad{})
	add(3, "shared", zonePriority(maxTurn, 4), &chunkLoad{})
	add(4, "entity", prioNeeded, nil)
	p.reorder([]loadOrder{
		{pos: mcdb.ChunkPos{1, 0}, prio: zonePriority(maxTurn, 50)},
		{pos: mcdb.ChunkPos{2, 0}, prio: zonePriority(maxTurn, 2)},
		{pos: mcdb.ChunkPos{3, 0}, prio: zonePriority(maxTurn, 70), atLeast: true},
		{pos: mcdb.ChunkPos{4, 0}, prio: zonePriority(maxTurn, 80)},
		{pos: mcdb.ChunkPos{5, 0}, prio: zonePriority(maxTurn, 0)}, // nothing queued
	})
	close(hold)
	p.close()
	if want := []string{"entity", "ahead", "shared", "behind"}; !slices.Equal(got, want) {
		t.Errorf("ran %v, want %v", got, want)
	}
}
