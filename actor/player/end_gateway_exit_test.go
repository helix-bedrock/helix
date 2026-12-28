package player

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestGatewayOrigin walks the outer gateway search over fake land: in over land, out
// over the void, 16 blocks a step and at most 16 steps each way.
func TestGatewayOrigin(t *testing.T) {
	from800 := func(cx, _ int32) bool { return cx >= 50 }
	everywhere := func(int32, int32) bool { return true }
	for _, c := range []struct {
		name   string
		x, z   int
		land   func(int32, int32) bool
		ox, oz int
	}{
		{"land from x 800", 96, 0, from800, 800, 0},
		{"no land", 96, 0, nil, 1280, 0},
		{"land everywhere", 96, 0, everywhere, 768, 0},
		{"west", -96, 0, nil, -1280, 0},
		{"no heading", 0, 0, everywhere, 0, 0},
	} {
		if ox, oz := gatewayOrigin(c.x, c.z, c.land); ox != c.ox || oz != c.oz {
			t.Errorf("%s: origin %d, %d, want %d, %d", c.name, ox, oz, c.ox, c.oz)
		}
	}
}

// TestLinkEndGateway links a gateway with no land out on its heading: an island is made
// 1280 blocks out at height 75, the outer gateway goes 10 above it with its exit by the
// first gateway, the first gateway's exit is on the island under the outer frame, and a
// player walking in lands there.
func TestLinkEndGateway(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	p.s.end = d
	at := cube.Pos{8, -1, 0}
	var g *EndGateway
	runIn(t, d, func(r *world.Region) {
		setNamed(t, p, r, at, blockname.EndGateway, nil)
		g = p.s.gatewayAt(r, at)
	})
	if g == nil {
		t.Fatal("no gateway block entity")
	}
	// A test player loads no chunks around itself: hold the landing chunk as a real player's
	// view would, and from before the link on. Saved and loaded again after it, the outer
	// gateway checks both exits as in BDS and moves the first one's a block down.
	hold := d.KeepLoaded(world.Chunks(chunkAt(cube.Pos{1280, 76, 0})), true)
	defer hold.Release()
	done := make(chan cube.Pos, 1)
	p.s.LinkEndGateway(at, false, func(outer cube.Pos, ok bool) {
		if !ok {
			t.Error("link failed")
		}
		done <- outer
	})
	var outer cube.Pos
	select {
	case outer = <-done:
	case <-time.After(time.Minute):
		t.Fatal("link never finished")
	}
	if want := (cube.Pos{1280, 85, 0}); outer != want {
		t.Fatalf("outer gateway at %v, want %v", outer, want)
	}
	d.RunAt(chunkAt(outer), func(r *world.Region) {
		defer close(done)
		blocks := p.s.reg.Blocks
		for dy, want := range map[int]string{0: blockname.EndGateway, 2: blockname.Bedrock, -2: blockname.Bedrock, -10: blockname.EndStone} {
			if b, _ := r.Block(outer.Add(cube.Pos{0, dy, 0}), 0); blocks.Name(b) != want {
				t.Errorf("%d above the outer gateway: %s, want %s", dy, blocks.Name(b), want)
			}
		}
		if gate := p.s.gatewayAt(r, outer); gate == nil || gate.Exit() != (cube.Pos{8, -2, 0}) {
			t.Errorf("outer gateway %v, want its exit on the stone by the first", gate)
		}
	})
	<-done
	if t.Failed() {
		t.FailNow()
	}
	runIn(t, d, func(*world.Region) {
		if want := (cube.Pos{1280, 76, 0}); g.Exit() != want {
			t.Fatalf("first gateway's exit %v, want %v", g.Exit(), want)
		}
	})
	runIn(t, d, func(*world.Region) { p.teleportFeet(mgl32.Vec3{8.5, -1, 0.5}, p.entity.Rotation()) })
	want := mgl32.Vec3{1280.5, 77, 0.5}
	waitArrival(t, d, p.entity, want, func(pos mgl32.Vec3) bool { return pos.Sub(mgl32.Vec3{0, posHeight, 0}) == want })
}

// waitArrival waits until e is in the region of the chunk at to and there holds for its
// position. It reads e only in that region's turn, as only the region e is in may, and
// loads nothing.
func waitArrival(t *testing.T, d *world.Dimension, e *world.Entity, to mgl32.Vec3, there func(pos mgl32.Vec3) bool) {
	t.Helper()
	var arrived atomic.Bool
	var last atomic.Pointer[mgl32.Vec3]
	for deadline := time.Now().Add(time.Minute); !arrived.Load(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not at %v in time, last seen in its region at %v", to, last.Load())
		}
		d.RunIfLoaded(chunkAt(world.BlockAt(to)), func(r *world.Region) {
			if e.Region() != r {
				return
			}
			pos := e.Position()
			last.Store(&pos)
			if there(pos) {
				arrived.Store(true)
			}
		})
	}
}

// TestEndGatewayNBT saves a gateway through NBT, as a chunk save does, and loads it back
// with its exit: the exit list then comes back as []int32.
func TestEndGatewayNBT(t *testing.T) {
	p := testPlayer(t)
	g := &EndGateway{s: p.s, age: 7, exit: cube.Pos{1280, 76, -3}}
	b, err := nbt.MarshalEncoding(g.SaveData(cube.Pos{1, 2, 3}), nbt.LittleEndian)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := nbt.UnmarshalEncoding(b, &m, nbt.LittleEndian); err != nil {
		t.Fatal(err)
	}
	if back := p.s.loadEndGateway(m); back.exit != g.exit || back.age != 7 || back.findExit {
		t.Fatalf("loaded exit %v age %d find %v, want %v 7 false", back.exit, back.age, back.findExit, g.exit)
	}
}

// TestLinkRingGateway builds a ring gateway with its partner, as a dragon's death does:
// the ring gateway gets its frame and an exit by the outer one.
func TestLinkRingGateway(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	p.s.end = d
	at := cube.Pos{96, 20, 0}
	done := make(chan bool, 1)
	p.s.LinkEndGateway(at, true, func(_ cube.Pos, ok bool) { done <- ok })
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("link failed")
		}
	case <-time.After(time.Minute):
		t.Fatal("link never finished")
	}
	regiontest.Run(d, chunkAt(at), func(r *world.Region) {
		blocks := p.s.reg.Blocks
		for dy, want := range map[int]string{0: blockname.EndGateway, 1: blockname.Bedrock, 2: blockname.Bedrock} {
			if b, _ := r.Block(at.Add(cube.Pos{0, dy, 0}), 0); blocks.Name(b) != want {
				t.Errorf("%d above the ring gateway: %s, want %s", dy, blocks.Name(b), want)
			}
		}
		if g := p.s.gatewayAt(r, at); g == nil || g.Exit() != (cube.Pos{1280, 76, 0}) {
			t.Errorf("ring gateway %v, want its exit at 1280, 76, 0", g)
		}
	})
}

// TestGatewayUnloadedExit sends a dropped item through a gateway whose exit chunk no
// region holds: it waits for the chunk to load and then goes.
func TestGatewayUnloadedExit(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	p.s.end = d
	at, exit := cube.Pos{4, -1, 4}, cube.Pos{2000, 60, 2000}
	var item *ItemActor
	runIn(t, d, func(r *world.Region) {
		setNamed(t, p, r, at, blockname.EndGateway, nil)
		p.s.gatewayAt(r, at).SetExit(r, at, exit)
		p.teleportFeet(mgl32.Vec3{12.5, -1, 12.5}, p.entity.Rotation())
		item = p.s.SpawnItem(d, ItemStack{Name: "minecraft:stone", Count: 1}, mgl32.Vec3{4.5, -0.9, 4.5}, mgl32.Vec3{})
	})
	if item == nil {
		t.Fatal("no item")
	}
	want := mgl32.Vec3{2000.5, 61, 2000.5}
	// It falls once there: x and z tell it went.
	waitArrival(t, d, item.entity, want, func(at mgl32.Vec3) bool {
		return at[0] == want[0] && at[2] == want[2] && at[1] <= want[1]
	})
}

// gatewayWait is how long TestVerifyEndGateway waits for each move of an exit: it makes many chunks for one, which
// takes long on a slow computer.
const gatewayWait = time.Minute

// TestVerifyEndGateway checks exits as a load does: one on firm ground stays, one in the
// air gets an island built at it and moves onto its top, and a near-origin exit never
// checked moves out on the gateway's heading.
func TestVerifyEndGateway(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	p.s.end = d
	firm, air := cube.Pos{4, -1, 4}, cube.Pos{8, -1, 8}
	// The gateway within 32 blocks of an exit is the partner, whose own exit is checked too: none
	// is that near this one.
	inAir := cube.Pos{60, 5, 60}
	var gFirm, gAir *EndGateway
	runIn(t, d, func(r *world.Region) {
		setNamed(t, p, r, firm, blockname.EndGateway, nil)
		setNamed(t, p, r, air, blockname.EndGateway, nil)
		gFirm, gAir = p.s.gatewayAt(r, firm), p.s.gatewayAt(r, air)
		gFirm.SetExit(r, firm, cube.Pos{12, -1, 12})
		gAir.SetExit(r, air, inAir)
	})
	p.s.VerifyEndGateway(air, inAir, false)
	deadline := time.Now().Add(gatewayWait)
	for {
		var exit cube.Pos
		runIn(t, d, func(*world.Region) { exit = gAir.exit })
		if exit == inAir {
			// Not moved yet, or moved onto the island's middle: the island tells.
			var stone string
			regiontest.Run(d, chunkAt(exit), func(r *world.Region) {
				b, _ := r.Block(exit, 0)
				stone = p.s.reg.Blocks.Name(b)
			})
			if stone == blockname.EndStone {
				break
			}
		} else {
			t.Fatalf("air exit moved to %v, want the island's middle", exit)
		}
		if time.Now().After(deadline) {
			t.Fatal("no island at the air exit")
		}
		time.Sleep(50 * time.Millisecond)
	}
	// The other gateway is the partner here: its exit moves once the firm one was looked at.
	p.s.VerifyEndGateway(firm, cube.Pos{12, -1, 12}, false)
	waitRegion(t, d, func(*world.Region) bool { return gAir.exit != inAir })
	runIn(t, d, func(*world.Region) {
		if gFirm.exit != (cube.Pos{12, -1, 12}) {
			t.Errorf("firm exit moved to %v", gFirm.exit)
		}
	})

	// With no land the heading walks out to 1280 blocks: 905, 905 on the diagonal.
	p.s.VerifyEndGateway(firm, cube.Pos{12, -1, 12}, true)
	deadline = time.Now().Add(gatewayWait)
	for {
		var exit cube.Pos
		runIn(t, d, func(*world.Region) { exit = gFirm.exit })
		if exit[0] >= 905-16 && exit[0] <= 905+16 && exit[2] >= 905-16 && exit[2] <= 905+16 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("bad exit at %v, want it by 905, 905", exit)
		}
		time.Sleep(50 * time.Millisecond)
	}

	var saved, checked map[string]any
	runIn(t, d, func(*world.Region) { saved, checked = gAir.SaveData(air), gAir.SaveData(air) })
	saved[endGatewayCheckedTag] = uint8(0)
	if g := p.s.loadEndGateway(saved); !g.verify || g.checked {
		t.Errorf("loaded verify %v checked %v, want true false", g.verify, g.checked)
	}
	if g := p.s.loadEndGateway(checked); !g.checked {
		t.Error("saved gateway not marked checked")
	}
}

// heldGenerator makes empty chunks, those away from chunk 0, 0 not before open is closed.
type heldGenerator struct{ open chan struct{} }

// Generate implements world.Generator.
func (g heldGenerator) Generate(pos mcdb.ChunkPos, _ *chunk.Chunk) error {
	if pos != (mcdb.ChunkPos{}) {
		<-g.open
	}
	return nil
}

// TestWhenLoadedOutlastsFastTicks checks that gateway work still waits for its chunks when the
// world ticks far faster than they load, as in a tick sprint: it gives up once gatewayLoadWait of
// real time is over, never sooner, however many ticks ran. A computer so slow that the time runs
// out during the sprint shows just that.
func TestWhenLoadedOutlastsFastTicks(t *testing.T) {
	t.Parallel()
	reg := regtest.Vanilla(t)
	db, err := mcdb.Config{Blocks: reg.Blocks, Upgrader: regtest.Upgrader(t)}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	gen := heldGenerator{open: make(chan struct{})}
	open := sync.OnceFunc(func() { close(gen.open) })
	conf := world.DefaultConfig()
	conf.Dim, conf.Store, conf.Blocks, conf.Biomes, conf.Generator = mcdb.End, db, reg.Blocks, reg.Biomes, gen
	d, err := world.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { open(); _ = d.Close() })
	loaded := make(chan bool, 1)
	asked := time.Now()
	whenLoaded(d, []mcdb.ChunkPos{{}, {1, 0}}, func(_ *world.Region, ok bool) { loaded <- ok })
	gaveUp := func(ran string) {
		if took := time.Since(asked); took < gatewayLoadWait {
			t.Fatalf("gave up %v after %v, want no sooner than %v", ran, took, gatewayLoadWait)
		}
	}
	const ticks = 5000
	sprinted := make(chan struct{})
	if err := d.Scheduler().Sprint(ticks, func(world.SprintResult) { close(sprinted) }); err != nil {
		t.Fatal(err)
	}
	<-sprinted
	select {
	case ok := <-loaded:
		if ok {
			t.Fatal("answered true before the chunks were loaded")
		}
		gaveUp("in the sprint")
		return
	default:
	}
	open()
	if !<-loaded {
		gaveUp("on chunks that were loading")
	}
}
